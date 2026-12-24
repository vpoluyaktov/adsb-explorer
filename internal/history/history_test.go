package history_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"adsb-explorer/internal/aircraft"
	"adsb-explorer/internal/config"
	"adsb-explorer/internal/feed"
	"adsb-explorer/internal/history"
	"adsb-explorer/internal/lookup"
)

var (
	t0   = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	home = &config.Location{Lat: 0, Lon: 0} // synthetic
)

// diskDir is the temporary directory on disk, for the cases about durability.
var diskDir = os.TempDir()

// Databases live in memory where possible: every commit syncs, which is slow.
func TestMain(m *testing.M) {
	if info, err := os.Stat("/dev/shm"); err == nil && info.IsDir() {
		if err := os.Setenv("TMPDIR", "/dev/shm"); err != nil {
			panic(err)
		}
	}
	os.Exit(m.Run())
}

type rig struct {
	t    *testing.T
	path string
	now  time.Time
	opts history.Options
	s    *history.Store
}

func open(t *testing.T, modify ...func(*history.Options)) *rig {
	t.Helper()
	r := &rig{t: t, path: filepath.Join(t.TempDir(), history.FileName), now: t0}
	r.opts = history.Options{Location: home, TimeZone: time.UTC, Logger: slog.New(slog.DiscardHandler),
		Clock: func() time.Time { return r.now }}
	for _, m := range modify {
		m(&r.opts)
	}
	r.reopen()
	t.Cleanup(func() { _ = r.s.Close() })
	return r
}

func (r *rig) reopen() {
	r.t.Helper()
	s, err := history.Open(context.Background(), r.path, r.opts)
	if err != nil {
		r.t.Fatal(err)
	}
	r.s = s
}

func snapshot(at time.Time, list ...aircraft.Aircraft) feed.Snapshot {
	return feed.Snapshot{Now: at, Decoder: feed.DecoderStatus{OK: true}, Aircraft: list}
}

func (r *rig) record(list ...aircraft.Aircraft) {
	r.t.Helper()
	if err := r.s.Record(context.Background(), snapshot(r.now, list...)); err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) report() history.Report {
	r.t.Helper()
	report, err := r.s.Report(context.Background())
	if err != nil {
		r.t.Fatal(err)
	}
	return report
}

// north is an aircraft nm nautical miles north of home.
func north(hex string, nm float64) aircraft.Aircraft {
	lat, lon, age := nm/(3440.065*math.Pi/180), 0.0, 0.0
	return aircraft.Aircraft{Hex: hex, Lat: &lat, Lon: &lon, SeenPos: &age}
}

func asJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestEmptyReport(t *testing.T) {
	t.Parallel()
	want := `{"farthest":null,"today":{"day":"2026-01-01","aircraft":0},"days":[],"recording":true}`
	if got := asJSON(t, open(t).report()); got != want {
		t.Errorf("got %s", got)
	}
}

func TestReportShape(t *testing.T) {
	t.Parallel()
	r := open(t)
	a := north("abc123", 142.3)
	alt, age := 35000.0, 4.0
	a.Flight, a.Altitude, a.SeenPos = "TEST123", &alt, &age
	r.record(a, aircraft.Aircraft{Hex: "def456"})
	want := `{"farthest":{"hex":"abc123","flight":"TEST123","nm":142.3,"time":"2026-01-01T11:59:56Z","altitude":35000},` +
		`"today":{"day":"2026-01-01","aircraft":2,"farthest_nm":142.3},` +
		`"days":[{"day":"2026-01-01","aircraft":2,"farthest_nm":142.3}],"recording":true}`
	if got := asJSON(t, r.report()); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestFarthestRules(t *testing.T) {
	t.Parallel()
	age := func(a aircraft.Aircraft, s float64) aircraft.Aircraft { a.SeenPos = &s; return a }
	noAge := north("a1", 50)
	noAge.SeenPos = nil
	tests := []struct {
		name string
		a    aircraft.Aircraft
		want float64 // 0: no record
	}{
		{"position age 10 s", age(north("a1", 50), 10), 50},
		{"position older than 10 s", age(north("a1", 50), 10.1), 0},
		{"no position age", noAge, 0},
		{"no position", aircraft.Aircraft{Hex: "a1"}, 0},
		{"300 nm", north("a1", 299.99), 300},
		{"beyond 300 nm", north("a1", 300.01), 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := open(t)
			r.record(tt.a)
			report := r.report()
			if report.Today.Aircraft != 1 {
				t.Errorf("aircraft = %d: it counts even without a distance", report.Today.Aircraft)
			}
			if tt.want == 0 {
				if report.Farthest != nil || report.Today.FarthestNM != nil {
					t.Errorf("recorded %+v", report.Farthest)
				}
				return
			}
			if report.Farthest == nil || report.Farthest.NM != tt.want {
				t.Errorf("farthest %+v, want %v", report.Farthest, tt.want)
			}
		})
	}
}

func TestNoLocationNoDistance(t *testing.T) {
	t.Parallel()
	r := open(t, func(o *history.Options) { o.Location = nil })
	r.record(north("a1", 50))
	if report := r.report(); report.Farthest != nil || report.Today.Aircraft != 1 {
		t.Errorf("%+v", report)
	}
}

func TestDistinctCountAndMaximum(t *testing.T) {
	t.Parallel()
	r := open(t)
	r.record(north("a1", 50), north("b2", 20))
	r.record(north("a1", 40))
	ground := north("b2", 80)
	ground.OnGround = true
	r.record(ground, north("a1", 45))
	report := r.report()
	if report.Today.Aircraft != 2 || *report.Today.FarthestNM != 80 || report.Farthest.Hex != "b2" {
		t.Errorf("%s", asJSON(t, report))
	}
	if report.Farthest.Altitude == nil || *report.Farthest.Altitude != 0 {
		t.Errorf("ground altitude %v", report.Farthest.Altitude)
	}
}

func TestIgnoredSnapshots(t *testing.T) {
	t.Parallel()
	r := open(t)
	down := snapshot(t0, north("a1", 50))
	down.Decoder.OK = false
	for _, s := range []feed.Snapshot{down, snapshot(t0)} {
		if err := r.s.Record(context.Background(), s); err != nil {
			t.Fatal(err)
		}
	}
	if got := r.report(); len(got.Days) != 0 {
		t.Errorf("%+v", got)
	}
}

func TestDayRolloverUsesLocalTime(t *testing.T) {
	t.Parallel()
	zone := time.FixedZone("test", -5*3600)
	r := open(t, func(o *history.Options) { o.TimeZone = zone })
	r.now = time.Date(2026, 1, 2, 4, 59, 59, 0, time.UTC) // still 1 January locally
	r.record(north("a1", 100))
	if got := r.report().Today.Day; got != "2026-01-01" {
		t.Fatalf("today %s", got)
	}
	r.now = r.now.Add(time.Second)
	if today := r.report().Today; today.Day != "2026-01-02" || today.Aircraft != 0 || today.FarthestNM != nil {
		t.Errorf("new day before data: %+v", today)
	}
	// Same aircraft counts again, and the daily maximum starts over.
	r.record(north("a1", 10))
	report := r.report()
	if report.Today.Aircraft != 1 || *report.Today.FarthestNM != 10 || report.Farthest.NM != 100 {
		t.Errorf("%s", asJSON(t, report))
	}
	if len(report.Days) != 2 || report.Days[0].Day != "2026-01-01" || report.Days[1].Day != "2026-01-02" {
		t.Errorf("days not ascending: %+v", report.Days)
	}
}

func TestLastThirtyDaysWithDataAndAllTimeFarthest(t *testing.T) {
	t.Parallel()
	r := open(t)
	for i := range 35 {
		nm := 10.0
		if i == 0 {
			nm = 200
		}
		r.now = t0.AddDate(0, 0, 2*i) // gaps between days
		r.record(north("a1", nm))
	}
	report := r.report()
	if len(report.Days) != 30 || report.Days[0].Day != t0.AddDate(0, 0, 10).Format("2006-01-02") ||
		report.Days[29].Day != report.Today.Day {
		t.Errorf("%d days, first %s", len(report.Days), report.Days[0].Day)
	}
	if report.Farthest.NM != 200 {
		t.Errorf("all-time farthest comes from all days: %+v", report.Farthest)
	}
}

func TestPersistenceAndPermissions(t *testing.T) {
	t.Parallel()
	r := open(t)
	dir, err := os.MkdirTemp(diskDir, "history")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(dir); err != nil {
			t.Error(err)
		}
	})
	if err := r.s.Close(); err != nil {
		t.Fatal(err)
	}
	r.path = filepath.Join(dir, history.FileName)
	r.reopen()
	r.record(north("a1", 100), north("b2", 10))
	if err := r.s.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(r.path, 0o644); err != nil {
		t.Fatal(err)
	}
	r.reopen()
	info, err := os.Stat(r.path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("mode %v, %v", info.Mode(), err)
	}
	r.record(north("a1", 50))
	if got := r.report(); got.Today.Aircraft != 2 || *got.Today.FarthestNM != 100 {
		t.Errorf("after restart: %s", asJSON(t, got))
	}
}

func raw(t *testing.T, path, query string) int {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}()
	var n int
	if strings.HasPrefix(query, "SELECT") {
		err = db.QueryRow(query).Scan(&n)
	} else {
		_, err = db.Exec(query)
	}
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestSchemaVersion(t *testing.T) {
	t.Parallel()
	r := open(t)
	if got := raw(t, r.path, "SELECT user_version FROM pragma_user_version"); got != 2 {
		t.Errorf("user_version = %d", got)
	}
	raw(t, r.path, "PRAGMA user_version = 99")
	if _, err := history.Open(context.Background(), r.path, r.opts); err == nil {
		t.Error("a newer schema must be refused")
	}
}

func TestUnusableDatabase(t *testing.T) {
	t.Parallel()
	garbage := filepath.Join(t.TempDir(), "garbage.db")
	if err := os.WriteFile(garbage, []byte(strings.Repeat("not a database ", 100)), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{garbage, t.TempDir(), filepath.Join(t.TempDir(), "no", "dir.db")} {
		if _, err := history.Open(context.Background(), path, history.Options{}); err == nil {
			t.Errorf("%s: want error", path)
		}
	}
}

func TestNothingIsWrittenWithoutChange(t *testing.T) {
	t.Parallel()
	r := open(t)
	r.record(north("a1", 100))
	r.flush()
	for _, table := range []string{"seen", "days", "record"} {
		for _, op := range []string{"INSERT", "UPDATE"} {
			raw(t, r.path, "CREATE TRIGGER no_"+op+table+" BEFORE "+op+" ON "+table+" BEGIN SELECT RAISE(ABORT, 'write'); END")
		}
	}
	r.record(north("a1", 90))
	r.flush()
}

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// A failing database is logged once, recording resumes, and nothing is lost
// from the day's count.
func TestRunSurvivesDatabaseFailure(t *testing.T) {
	t.Parallel()
	logs := &syncBuffer{}
	var mu sync.Mutex
	now := t0
	r := open(t, func(o *history.Options) {
		o.Logger = slog.New(slog.NewTextHandler(logs, nil))
		o.Clock = func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	})
	raw(t, r.path, "CREATE TRIGGER broken BEFORE INSERT ON seen BEGIN SELECT RAISE(ABORT, 'disk full'); END")

	updates := make(chan feed.Snapshot)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); r.s.Run(ctx, updates) }()
	put := func(snap feed.Snapshot) {
		select {
		case updates <- snap:
		case <-time.After(10 * time.Second):
			t.Error("Run stopped consuming")
		}
	}
	// Each send is a minute later, so it is due for writing. The channel is
	// unbuffered: the second snapshot is taken only once Run is done with the
	// first. It comes from a decoder that is down, so handling it does nothing
	// and may overlap with what follows.
	send := func(hex string) {
		mu.Lock()
		now = now.Add(history.FlushInterval)
		mu.Unlock()
		put(snapshot(t0, north(hex, 1)))
		put(feed.Snapshot{})
	}
	send("a1")
	send("b2")
	if n := strings.Count(logs.String(), "level=ERROR"); n != 1 {
		t.Errorf("%d error lines:\n%s", n, logs)
	}
	raw(t, r.path, "DROP TRIGGER broken")
	send("a1")
	cancel()
	<-done
	if !strings.Contains(logs.String(), "recording again") {
		t.Errorf("recovery not logged:\n%s", logs)
	}
	if got := raw(t, r.path, "SELECT COUNT(*) FROM seen"); got != 2 {
		t.Errorf("%d aircraft written, want 2", got)
	}
}

func TestClosedDatabaseReturnsErrors(t *testing.T) {
	t.Parallel()
	r := open(t)
	if err := r.s.Close(); err != nil {
		t.Fatal(err)
	}
	r.now = r.now.Add(history.FlushInterval)
	if err := r.s.Record(context.Background(), snapshot(r.now, north("a1", 1))); err == nil {
		t.Error("Record: want error")
	}
	if _, err := r.s.Report(context.Background()); err == nil {
		t.Error("Report: want error")
	}
}

func TestAircraftCache(t *testing.T) {
	t.Parallel()
	r := open(t)
	ctx := context.Background()
	if _, _, found, err := r.s.LoadAircraft(ctx, "abc123"); found || err != nil {
		t.Errorf("empty cache: %v %v", found, err)
	}
	for _, data := range [][]byte{[]byte(`{"registration":"N00000"}`), nil} {
		if err := r.s.SaveAircraft(ctx, "abc123", data, t0); err != nil {
			t.Fatal(err)
		}
		got, fetched, found, err := r.s.LoadAircraft(ctx, "abc123")
		if !found || err != nil || string(got) != string(data) || !fetched.Equal(t0) {
			t.Errorf("%q %v %v %v", got, fetched, found, err)
		}
	}
}

type upstream struct{}

func (upstream) Aircraft(context.Context, string) (lookup.Aircraft, error) {
	return lookup.Aircraft{Registration: "N00000"}, nil
}

func (upstream) Route(context.Context, string) (lookup.Route, error) {
	a := &lookup.Airport{Name: "Secret Route Airport"}
	return lookup.Route{Airline: "Secret Route Airline", Origin: a, Destination: a}, nil
}

// adsbdb's terms forbid copying routes into another database.
func TestRoutesNeverReachTheDatabase(t *testing.T) {
	t.Parallel()
	r := open(t)
	s := lookup.NewService(lookup.Options{Provider: upstream{}, Cache: r.s, Wait: func(context.Context, time.Duration) error { return nil }})
	if got := s.Lookup(context.Background(), "abc123", "TEST123"); got.Route.Status != lookup.StatusOK {
		t.Fatalf("%+v", got)
	}
	if err := r.s.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(r.path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(data, []byte("N00000")) {
		t.Error("aircraft not persisted")
	}
	for _, leak := range []string{"Secret Route", "TEST123"} {
		if bytes.Contains(data, []byte(leak)) {
			t.Errorf("database contains %q", leak)
		}
	}
	r.reopen()
}
