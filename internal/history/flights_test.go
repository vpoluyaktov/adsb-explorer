package history_test

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"math"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"adsb-explorer/internal/aircraft"
	"adsb-explorer/internal/feed"
	"adsb-explorer/internal/history"
)

// All positions are synthetic, around 0,0.

func ptr[T any](v T) *T { return &v }

// flightRow is a row of the flights table.
type flightRow struct {
	ID                           int64
	Hex, Flight                  string
	First, Last                  int64
	MinAlt, MaxAlt, MinNM, MaxNM float64
	MaxNMTime                    int64
	Emergency                    string
	Points                       int
}

func (r *rig) db() *sql.DB {
	r.t.Helper()
	db, err := sql.Open("sqlite", r.path)
	if err != nil {
		r.t.Fatal(err)
	}
	r.t.Cleanup(func() { _ = db.Close() })
	return db
}

func (r *rig) flights() []flightRow {
	r.t.Helper()
	rows, err := r.db().Query(`SELECT id, hex, flight, first, last, min_alt, max_alt, min_nm, max_nm,
		max_nm_time, emergency, points FROM flights ORDER BY first, hex`)
	if err != nil {
		r.t.Fatal(err)
	}
	defer func() {
		if err := rows.Close(); err != nil {
			r.t.Error(err)
		}
	}()
	var out []flightRow
	for rows.Next() {
		var f flightRow
		if err := rows.Scan(&f.ID, &f.Hex, &f.Flight, &f.First, &f.Last, &f.MinAlt, &f.MaxAlt, &f.MinNM,
			&f.MaxNM, &f.MaxNMTime, &f.Emergency, &f.Points); err != nil {
			r.t.Fatal(err)
		}
		out = append(out, f)
	}
	if err := rows.Err(); err != nil {
		r.t.Fatal(err)
	}
	return out
}

func (r *rig) flush() {
	r.t.Helper()
	if err := r.s.Flush(context.Background()); err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) track(id int64) []feed.Point {
	r.t.Helper()
	points, err := r.s.Track(context.Background(), id)
	if err != nil {
		r.t.Fatal(err)
	}
	return points
}

func (r *rig) after(d time.Duration, list ...aircraft.Aircraft) {
	r.t.Helper()
	r.now = r.now.Add(d)
	r.record(list...)
}

func TestFlightSplitsAfterThirtyMinutesOfSilence(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		silence time.Duration
		want    int
	}{{history.FlightGap, 1}, {history.FlightGap + time.Second, 2}} {
		r := open(t)
		r.record(north("a1", 10))
		r.after(tt.silence, north("a1", 11))
		r.flush()
		if got := r.flights(); len(got) != tt.want {
			t.Errorf("silence %v: %d flights, want %d", tt.silence, len(got), tt.want)
		}
	}
}

// The decoder keeps listing a silent aircraft; its age counts as silence.
func TestSilenceIsMeasuredFromTheLastMessage(t *testing.T) {
	t.Parallel()
	r := open(t)
	a := north("a1", 10)
	a.Seen = ptr(40.0)
	r.record(a)
	r.flush()
	if f := r.flights()[0]; f.First != t0.Unix()-40 || f.Last != t0.Unix()-40 {
		t.Errorf("first %d last %d", f.First, f.Last)
	}
}

func TestFlightContinuesAfterRestart(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		down time.Duration
		want int
	}{{10 * time.Minute, 1}, {31 * time.Minute, 2}} {
		r := open(t)
		r.record(north("a1", 10))
		r.after(10*time.Second, north("a1", 11))
		if err := r.s.Close(); err != nil {
			t.Fatal(err)
		}
		r.now = r.now.Add(tt.down)
		r.reopen()
		r.record(north("a1", 12))
		r.flush()
		got := r.flights()
		if len(got) != tt.want {
			t.Fatalf("down %v: %d flights, want %d", tt.down, len(got), tt.want)
		}
		if tt.want == 1 {
			if f := got[0]; f.First != t0.Unix() || f.MinNM != 10 || f.MaxNM != 12 || f.Points != 3 || len(r.track(f.ID)) != 3 {
				t.Errorf("continued flight %+v, track %v", f, r.track(f.ID))
			}
		} else if len(r.track(got[0].ID)) != 2 || len(r.track(got[1].ID)) != 1 {
			t.Errorf("tracks %v / %v", r.track(got[0].ID), r.track(got[1].ID))
		}
	}
}

func TestFlightSummary(t *testing.T) {
	t.Parallel()
	r := open(t)
	a := north("a1", 20)
	a.Altitude = ptr(5000.0)
	r.record(a)
	b := north("a1", 40)
	b.Flight, b.Altitude, b.Emergency = "TEST123", ptr(9000.0), aircraft.EmergencyGeneral
	r.after(10*time.Second, b)
	c := north("a1", 5)
	c.OnGround = true
	r.after(10*time.Second, c) // callsign and emergency are kept
	far := north("a1", 301)    // implausible, but still a track point
	r.after(10*time.Second, far)
	r.flush()
	got := r.flights()
	if len(got) != 1 {
		t.Fatalf("%+v", got)
	}
	want := flightRow{
		ID: got[0].ID, Hex: "a1", Flight: "TEST123", First: t0.Unix(), Last: t0.Unix() + 30,
		MinAlt: 0, MaxAlt: 9000, MinNM: 5, MaxNM: 40, MaxNMTime: t0.Unix() + 10,
		Emergency: aircraft.EmergencyGeneral, Points: 4,
	}
	if got[0] != want {
		t.Errorf("got  %+v\nwant %+v", got[0], want)
	}
}

func TestAircraftWithoutPositionIsRecordedWithoutTrack(t *testing.T) {
	t.Parallel()
	r := open(t)
	r.record(aircraft.Aircraft{Hex: "a1"})
	r.flush()
	got := r.flights()
	if len(got) != 1 || got[0].Points != 0 {
		t.Fatalf("%+v", got)
	}
	if track := r.track(got[0].ID); track == nil || len(track) != 0 {
		t.Errorf("track %#v, want empty and not nil", track)
	}
}

func TestFewerThanThreeMessagesIsNotRecorded(t *testing.T) {
	t.Parallel()
	r := open(t)
	a, b := north("a1", 1), north("b2", 2)
	a.Messages, b.Messages = ptr[int64](2), ptr[int64](3)
	r.record(a, b)
	r.flush()
	if got := r.flights(); len(got) != 1 || got[0].Hex != "b2" {
		t.Fatalf("%+v", got)
	}
	a.Messages = ptr[int64](3)
	r.after(10*time.Second, a)
	r.flush()
	if got := r.flights(); len(got) != 2 {
		t.Errorf("enough messages later: %+v", got)
	}
}

func TestBadSnapshotsRecordNoFlights(t *testing.T) {
	t.Parallel()
	r := open(t)
	down := snapshot(t0, north("a1", 50))
	down.Decoder.OK = false
	if err := r.s.Record(context.Background(), down); err != nil {
		t.Fatal(err)
	}
	r.flush()
	if got := r.flights(); len(got) != 0 {
		t.Errorf("%+v", got)
	}
}

func TestTrackThinning(t *testing.T) {
	t.Parallel()
	r := open(t)
	n := 0
	step := func(after time.Duration, track, alt float64, keep bool) {
		t.Helper()
		n++
		a := north("a1", float64(n))
		a.Track, a.Altitude = &track, &alt
		r.after(after, a)
		r.flush()
		want := len(r.track(r.flights()[0].ID))
		kept := want > 0 && r.track(r.flights()[0].ID)[want-1].T == r.now.Unix()
		if kept != keep {
			t.Errorf("step %d (+%v, track %v, alt %v): kept %v, want %v", n, after, track, alt, kept, keep)
		}
	}
	step(0, 90, 1000, true)              // first
	step(4*time.Second, 90, 1000, false) // too soon
	step(time.Second, 90, 1000, true)    // 5 s after the last kept
	step(time.Second, 94, 1000, false)   // small turn
	step(time.Second, 95, 1000, true)    // 5 degrees
	step(time.Second, 95, 1199, false)   // small climb
	step(time.Second, 95, 1200, true)    // 200 ft
	step(time.Second, 95, 1000, true)    // 200 ft down
	step(time.Second, 358, 1000, true)
	step(time.Second, 2, 1000, false) // 4 degrees across north
	step(time.Second, 3, 1000, true)  // 5 degrees across north
}

func TestUnchangedPositionAddsNoPoint(t *testing.T) {
	t.Parallel()
	r := open(t)
	r.record(north("a1", 10))
	r.after(time.Minute, north("a1", 10))
	r.flush()
	if f := r.flights()[0]; f.Points != 1 || f.Last != t0.Unix()+60 {
		t.Errorf("%+v", f)
	}
}

// Points keep what was received, across several written chunks.
func TestTrackValuesSurviveStorage(t *testing.T) {
	t.Parallel()
	r := open(t)
	var want []feed.Point
	alts := []*float64{ptr(35000.0), nil, ptr(-125.0), ptr(0.0), ptr(36025.0)}
	for i, alt := range alts {
		lat, lon := 0.12345*float64(i)-0.3, -0.54321*float64(i)+1
		a := aircraft.Aircraft{Hex: "a1", Lat: &lat, Lon: &lon, Altitude: alt, SeenPos: ptr(2.0)}
		r.after(10*time.Second, a)
		want = append(want, feed.Point{T: r.now.Unix() - 2, Lat: lat, Lon: lon, Alt: alt})
		if i%2 == 0 {
			r.flush()
		}
	}
	r.flush()
	got := r.track(r.flights()[0].ID)
	if len(got) != len(want) {
		t.Fatalf("%d points, want %d", len(got), len(want))
	}
	for i := range got {
		g, w := got[i], want[i]
		if g.T != w.T || math.Abs(g.Lat-w.Lat) > 1e-5 || math.Abs(g.Lon-w.Lon) > 1e-5 || !reflect.DeepEqual(g.Alt, w.Alt) {
			t.Errorf("point %d: %+v, want %+v", i, g, w)
		}
	}
	// About 2 MB a day at most: a point takes a few bytes.
	var size int
	if err := r.db().QueryRow("SELECT SUM(LENGTH(data)) FROM track").Scan(&size); err != nil || size > 14*len(want) {
		t.Errorf("%d bytes for %d points, %v", size, len(want), err)
	}
}

func TestFlightsAreWrittenOncePerMinute(t *testing.T) {
	t.Parallel()
	r := open(t)
	r.record(north("a1", 1))
	for i := 1; i < 60; i++ {
		r.after(time.Second, north("a1", float64(i+1)))
		if got := r.flights(); len(got) != 0 {
			t.Fatalf("written after %d s", i)
		}
	}
	r.after(time.Second, north("a1", 61))
	got := r.flights()
	if len(got) != 1 || got[0].MaxNM != 61 {
		t.Fatalf("after a minute: %+v", got)
	}
	r.after(10*time.Second, north("a1", 62))
	if f := r.flights()[0]; f.MaxNM != 61 {
		t.Errorf("written again too early: %+v", f)
	}
}

func TestCloseWritesPendingFlights(t *testing.T) {
	t.Parallel()
	r := open(t)
	r.record(north("a1", 1))
	if err := r.s.Close(); err != nil {
		t.Fatal(err)
	}
	if got := r.flights(); len(got) != 1 {
		t.Errorf("%+v", got)
	}
}

// One flush is one transaction.
func TestFailedFlushWritesNothingAndKeepsEverything(t *testing.T) {
	t.Parallel()
	logs := &syncBuffer{}
	r := open(t, func(o *history.Options) { o.Logger = slog.New(slog.NewTextHandler(logs, nil)) })
	if !r.s.Recording() {
		t.Fatal("not recording at the start")
	}
	r.record(north("a1", 1), north("b2", 2))
	raw(t, r.path, "CREATE TRIGGER broken BEFORE INSERT ON flights WHEN NEW.hex = 'b2' BEGIN SELECT RAISE(ABORT, 'disk full'); END")
	for range 3 {
		if err := r.s.Flush(context.Background()); err == nil {
			t.Fatal("want error")
		}
	}
	if got := r.flights(); len(got) != 0 {
		t.Errorf("partly written: %+v", got)
	}
	if r.s.Recording() || r.report().Recording {
		t.Error("still reports recording")
	}
	if n := strings.Count(logs.String(), "level=ERROR"); n != 1 {
		t.Errorf("%d error lines:\n%s", n, logs)
	}
	raw(t, r.path, "DROP TRIGGER broken")
	r.flush()
	got := r.flights()
	if len(got) != 2 || len(r.track(got[0].ID)) != 1 || len(r.track(got[1].ID)) != 1 {
		t.Errorf("after recovery: %+v", got)
	}
	if !r.s.Recording() || !strings.Contains(logs.String(), "recording again") {
		t.Errorf("not recovered:\n%s", logs)
	}
}

// A flight that ends during an outage is still written afterwards.
func TestFlightEndingDuringOutageIsKept(t *testing.T) {
	t.Parallel()
	r := open(t)
	r.record(north("a1", 1))
	raw(t, r.path, "CREATE TRIGGER broken BEFORE INSERT ON flights BEGIN SELECT RAISE(ABORT, 'disk full'); END")
	r.now = r.now.Add(time.Hour)
	if err := r.s.Flush(context.Background()); err == nil {
		t.Fatal("want error")
	}
	raw(t, r.path, "DROP TRIGGER broken")
	r.flush()
	if got := r.flights(); len(got) != 1 || got[0].Points != 1 {
		t.Errorf("%+v", got)
	}
}

func TestRecordingPausesBelow200MB(t *testing.T) {
	t.Parallel()
	free, fail := uint64(history.MinFreeSpace-1), error(nil)
	r := open(t, func(o *history.Options) { o.FreeSpace = func() (uint64, error) { return free, fail } })
	r.record(north("a1", 1))
	r.flush()
	// Nothing is written, but what waits to be written is still reported.
	if got := r.flights(); len(got) != 0 || raw(t, r.path, "SELECT COUNT(*) FROM days") != 0 {
		t.Errorf("written while low on space: %+v", got)
	}
	if report := r.report(); report.Today.Aircraft != 1 || report.Recording || r.s.Recording() {
		t.Errorf("paused: %s", asJSON(t, report))
	}
	free = history.MinFreeSpace
	r.after(time.Minute, north("a1", 2))
	if got := r.flights(); len(got) != 1 || got[0].Points != 2 || !r.s.Recording() || r.report().Today.Aircraft != 1 {
		t.Errorf("after space returned: %+v, %+v", got, r.report())
	}
	// An unknown amount counts as enough.
	free, fail = 0, errors.New("unsupported")
	r.after(time.Minute, north("b2", 2))
	r.flush()
	if got := r.flights(); len(got) != 2 {
		t.Errorf("unknown free space: %+v", got)
	}
}

// days counts the rows of table.
func (r *rig) count(table string) int {
	r.t.Helper()
	var n int
	if err := r.db().QueryRow("SELECT COUNT(*) FROM " + table).Scan(&n); err != nil {
		r.t.Fatal(err)
	}
	return n
}

func retention(flights, stats int) func(*history.Options) {
	return func(o *history.Options) { o.HistoryDays, o.StatsDays = flights, stats }
}

const day = 24 * time.Hour

// age writes one aircraft, then prunes with the clock that much later.
func aged(t *testing.T, age time.Duration, flights, stats int) *rig {
	t.Helper()
	r := open(t, retention(flights, stats))
	r.record(north("a1", 100))
	if err := r.s.Close(); err != nil {
		t.Fatal(err)
	}
	r.now = r.now.Add(age)
	r.reopen()
	r.flush()
	return r
}

func TestFlightRetentionLimit(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		age  time.Duration
		want int
	}{{30 * day, 1}, {30*day + time.Second, 0}} {
		r := aged(t, tt.age, 30, 365)
		if r.count("flights") != tt.want || r.count("track") != tt.want || r.count("days") != 1 {
			t.Errorf("after %v: %d flights, %d chunks, %d days", tt.age, r.count("flights"), r.count("track"), r.count("days"))
		}
	}
}

func TestStatisticsRetentionLimit(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		age  time.Duration
		want int
	}{{365 * day, 1}, {366 * day, 0}} {
		r := aged(t, tt.age, 30, 365)
		if got := r.count("days"); got != tt.want {
			t.Errorf("after %v: %d days, want %d", tt.age, got, tt.want)
		}
		// The all-time record is kept for good.
		if report := r.report(); report.Farthest == nil || report.Farthest.NM != 100 || report.Farthest.FlightID != nil {
			t.Errorf("after %v: %s", tt.age, asJSON(t, report))
		}
	}
}

func TestZeroKeepsEverything(t *testing.T) {
	t.Parallel()
	r := aged(t, 3000*day, 0, 0)
	if r.count("flights") != 1 || r.count("track") != 1 || r.count("days") != 1 {
		t.Errorf("%d flights, %d chunks, %d days", r.count("flights"), r.count("track"), r.count("days"))
	}
}

// Which aircraft were seen only matters while the day lasts.
func TestSeenIsPrunedAfterItsDay(t *testing.T) {
	t.Parallel()
	r := aged(t, day, 30, 365)
	if r.count("seen") != 0 || r.report().Days[0].Aircraft != 1 {
		t.Errorf("%d seen rows, %s", r.count("seen"), asJSON(t, r.report()))
	}
	if same := aged(t, time.Hour, 30, 365); same.count("seen") != 1 {
		t.Error("today's aircraft must be kept")
	}
}

func TestPruningIsDaily(t *testing.T) {
	t.Parallel()
	r := open(t, retention(1, 0))
	r.record(north("a1", 1))
	r.flush() // prunes; the next time is a day later
	r.now = r.now.Add(23 * time.Hour)
	r.flush()
	raw(t, r.path, "UPDATE flights SET last = last - 172800")
	r.now = r.now.Add(30 * time.Minute)
	r.flush()
	if len(r.flights()) != 1 {
		t.Fatal("pruned again within a day")
	}
	r.now = r.now.Add(31 * time.Minute)
	r.flush()
	if got := r.flights(); len(got) != 0 {
		t.Errorf("not pruned after a day: %+v", got)
	}
}

// Close reports what it could not write instead of dropping it silently.
func TestCloseReportsDroppedData(t *testing.T) {
	t.Parallel()
	r := open(t, func(o *history.Options) { o.FreeSpace = func() (uint64, error) { return 0, nil } })
	r.record(north("a1", 1))
	if err := r.s.Close(); err == nil {
		t.Error("want an error for the dropped data")
	}
}

// A failed statistics write must not leave "not recording" stuck, also when the
// aircraft has left meanwhile.
func TestRecordingRecoversAfterTheAircraftLeft(t *testing.T) {
	t.Parallel()
	r := open(t)
	raw(t, r.path, "CREATE TRIGGER broken BEFORE INSERT ON seen BEGIN SELECT RAISE(ABORT, 'disk full'); END")
	r.record(north("a1", 1))
	if err := r.s.Flush(context.Background()); err == nil {
		t.Fatal("want error")
	}
	raw(t, r.path, "DROP TRIGGER broken")
	r.after(10 * time.Second)
	r.flush()
	if !r.s.Recording() || r.count("seen") != 1 {
		t.Errorf("recording %v, %d seen", r.s.Recording(), r.count("seen"))
	}
}

// The record must survive the pruning of its day after a migration too.
func TestMigratedRecordSurvivesPruning(t *testing.T) {
	t.Parallel()
	r := open(t, retention(30, 365))
	version1(t, r, "")
	r.now = t0.Add(800 * day)
	r.reopen()
	r.flush()
	if got := r.count("days"); got != 0 {
		t.Fatalf("%d days left", got)
	}
	if report := r.report(); report.Farthest == nil || report.Farthest.NM != 142.3 || report.Farthest.Flight != "TEST123" {
		t.Errorf("%s", asJSON(t, report))
	}
}

const schemaVersion1 = `
CREATE TABLE seen (day TEXT NOT NULL, hex TEXT NOT NULL, PRIMARY KEY (day, hex)) WITHOUT ROWID;
CREATE TABLE days (day TEXT PRIMARY KEY, aircraft INTEGER NOT NULL, far_hex TEXT, far_flight TEXT,
	far_nm REAL, far_time INTEGER, far_altitude REAL);
CREATE TABLE aircraft_cache (hex TEXT PRIMARY KEY, data BLOB NOT NULL, fetched INTEGER NOT NULL);
INSERT INTO seen VALUES ('2025-12-31', 'a1'), ('2025-12-31', 'b2');
INSERT INTO days VALUES ('2025-12-31', 2, 'a1', 'TEST123', 142.3, 1767182400, 35000);
INSERT INTO aircraft_cache VALUES ('a1', '{"registration":"N-00000","icao_type":"B39M"}', 1767182400),
	('b2', X'', 1767182400), ('c3', 'damaged', 1767182400);
PRAGMA user_version = 1;
`

// version1 replaces the database of r with one written by schema version 1.
func version1(t *testing.T, r *rig, extra string) {
	t.Helper()
	if err := r.s.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(r.path); err != nil {
		t.Fatal(err)
	}
	if _, err := r.db().Exec(schemaVersion1 + extra); err != nil {
		t.Fatal(err)
	}
}

func contents(t *testing.T, r *rig) []string {
	t.Helper()
	rows, err := r.db().Query(`SELECT 'seen ' || day || hex FROM seen
		UNION ALL SELECT 'days ' || day || aircraft || far_hex || far_flight || far_nm || far_time || far_altitude FROM days
		UNION ALL SELECT 'cache ' || hex || CAST(data AS TEXT) || fetched FROM aircraft_cache ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := rows.Close(); err != nil {
			t.Error(err)
		}
	}()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestMigrationFromVersion1KeepsAllData(t *testing.T) {
	t.Parallel()
	r := open(t)
	version1(t, r, "")
	before := contents(t, r)
	r.reopen()
	if got := contents(t, r); len(before) != 6 || !reflect.DeepEqual(got, before) {
		t.Errorf("after migration:\n%q\nbefore:\n%q", got, before)
	}
	if got := raw(t, r.path, "SELECT user_version FROM pragma_user_version"); got != 2 {
		t.Errorf("user_version = %d", got)
	}
	// Existing cache entries become searchable.
	if got := raw(t, r.path, "SELECT COUNT(*) FROM aircraft_cache WHERE hex = 'a1' AND reg_key = 'N00000'"); got != 1 {
		t.Error("registration not indexed")
	}
	if got := raw(t, r.path, "SELECT COUNT(*) FROM record WHERE hex = 'a1' AND nm = 142.3"); got != 1 {
		t.Error("all-time record not carried over")
	}
	if report := r.report(); report.Farthest == nil || report.Farthest.NM != 142.3 {
		t.Errorf("%s", asJSON(t, report))
	}
	r.record(north("a1", 1))
	r.flush()
	if len(r.flights()) != 1 {
		t.Error("cannot record after migration")
	}
}

func TestFailedMigrationLeavesVersion1Untouched(t *testing.T) {
	t.Parallel()
	r := open(t)
	version1(t, r, "CREATE TABLE track (x);")
	before := contents(t, r)
	if s, err := history.Open(context.Background(), r.path, r.opts); err == nil {
		_ = s.Close()
		t.Fatal("want error")
	}
	if got := contents(t, r); !reflect.DeepEqual(got, before) {
		t.Errorf("data changed: %q", got)
	}
	if got := raw(t, r.path, "SELECT user_version FROM pragma_user_version"); got != 1 {
		t.Errorf("user_version = %d", got)
	}
	if got := raw(t, r.path, "SELECT COUNT(*) FROM sqlite_master WHERE name = 'flights'"); got != 0 {
		t.Error("half migrated")
	}
}

func TestRecentTrailsForRestart(t *testing.T) {
	t.Parallel()
	r := open(t)
	r.record(north("a1", 1), north("b2", 1), aircraft.Aircraft{Hex: "c3"})
	r.after(15*time.Minute, north("a1", 2))
	r.after(time.Minute, north("a1", 3))
	if err := r.s.Close(); err != nil {
		t.Fatal(err)
	}
	r.reopen()
	since := r.now.Add(-feed.TrailMaxAge)
	trails, err := r.s.RecentTrails(context.Background(), since)
	if err != nil {
		t.Fatal(err)
	}
	if len(trails) != 1 || len(trails["a1"]) != 2 || trails["a1"][0].T != r.now.Unix()-60 || trails["a1"][1].T != r.now.Unix() {
		t.Errorf("%+v", trails)
	}
}

// Day statistics and the record are written with the flights, never per snapshot.
func TestStatisticsAreBatchedAndReportedAtOnce(t *testing.T) {
	t.Parallel()
	r := open(t)
	r.record(north("a1", 100))
	for _, table := range []string{"seen", "days", "record"} {
		var n int
		if err := r.db().QueryRow("SELECT COUNT(*) FROM " + table).Scan(&n); err != nil || n != 0 {
			t.Errorf("%s written before the flush: %d, %v", table, n, err)
		}
	}
	if got := r.report(); got.Today.Aircraft != 1 || got.Farthest == nil || got.Farthest.NM != 100 {
		t.Errorf("pending data not reported: %s", asJSON(t, got))
	}
	r.flush()
	if err := r.s.Close(); err != nil {
		t.Fatal(err)
	}
	r.reopen()
	if got := r.report(); got.Today.Aircraft != 1 || got.Farthest == nil || got.Farthest.NM != 100 {
		t.Errorf("after restart: %s", asJSON(t, got))
	}
}

// Each chunk starts with its format. An unknown one is an error for that flight
// only, and recording goes on.
func TestUnknownTrackFormat(t *testing.T) {
	t.Parallel()
	for name, data := range map[string]string{
		"unsupported track format 2": "X'0200000000'",
		"unsupported track format 0": "X'00'",
		"damaged track data":         "X''",
	} {
		r := open(t)
		r.record(north("a1", 1), north("b2", 2))
		r.flush()
		flights := r.flights()
		var first int
		if err := r.db().QueryRow("SELECT unicode(CAST(substr(data, 1, 1) AS TEXT)) FROM track LIMIT 1").Scan(&first); err != nil || first != 1 {
			t.Fatalf("format byte %d, %v", first, err)
		}
		raw(t, r.path, "UPDATE track SET data = "+data+" WHERE flight_id = (SELECT id FROM flights WHERE hex = 'a1')")
		if _, err := r.s.Track(context.Background(), flights[0].ID); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%s: %v", name, err)
		}
		if got := r.track(flights[1].ID); len(got) != 1 {
			t.Errorf("%s: other flight %v", name, got)
		}
		// The other trails are still restored.
		trails, err := r.s.RecentTrails(context.Background(), t0.Add(-feed.TrailMaxAge))
		if err == nil || !strings.Contains(err.Error(), name) || len(trails["b2"]) != 1 || len(trails["a1"]) != 0 {
			t.Errorf("%s: recent trails %v, %v", name, trails, err)
		}
		r.after(time.Minute, north("a1", 3), north("b2", 4))
		r.flush()
		if got := r.flights(); got[0].Points != 2 || got[1].Points != 2 || !r.s.Recording() {
			t.Errorf("%s: recording affected: %+v", name, got)
		}
	}
}
