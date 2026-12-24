package history_test

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"adsb-explorer/internal/aircraft"
	"adsb-explorer/internal/history"
)

func zoneRig(t *testing.T, name string) (*rig, *time.Location) {
	t.Helper()
	zone, err := time.LoadLocation(name)
	if err != nil {
		t.Skip(err)
	}
	return open(t, func(o *history.Options) { o.TimeZone = zone }), zone
}

func (r *rig) searchIn(zone *time.Location, params string) []string {
	r.t.Helper()
	values, err := url.ParseQuery(params)
	if err != nil {
		r.t.Fatal(err)
	}
	q, err := history.ParseQuery(values, zone)
	if err != nil {
		r.t.Fatal(err)
	}
	page, err := r.s.Search(context.Background(), q)
	if err != nil {
		r.t.Fatal(err)
	}
	got := hexes(page)
	slices.Sort(got)
	return got
}

// A date covers exactly its local day, whatever its length: each day gets a
// flight in its first and last second, and one on either side.
func TestDateFiltersAcrossDaylightSaving(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct{ zone, day string }{
		{"America/Los_Angeles", "2026-03-08"}, // 23 hours
		{"America/Los_Angeles", "2026-11-01"}, // 25 hours
		{"America/Santiago", "2026-09-05"},    // the next midnight does not exist
		{"America/Santiago", "2026-09-06"},    // starts at 01:00
		{"America/Havana", "2026-03-07"},      // the next midnight does not exist
		{"America/Havana", "2026-03-08"},      // starts at 01:00
		{"America/Havana", "2026-11-01"},      // midnight happens twice
	} {
		t.Run(tt.zone+" "+tt.day, func(t *testing.T) {
			r, zone := zoneRig(t, tt.zone)
			noon, err := time.ParseInLocation("2006-01-02 15", tt.day+" 12", zone)
			if err != nil {
				t.Fatal(err)
			}
			// The first and last second of the day, found on the clock itself.
			edge := func(step time.Duration) time.Time {
				at := noon
				for at.Add(step).In(zone).Format(time.DateOnly) == tt.day {
					at = at.Add(step)
				}
				return at
			}
			first, last := edge(-time.Second), edge(time.Second)
			for _, f := range []struct {
				hex string
				at  time.Time
			}{{"before", first.Add(-time.Second)}, {"first", first}, {"last", last}, {"after", last.Add(time.Second)}} {
				r.now = f.at
				r.record(aircraft.Aircraft{Hex: f.hex})
				r.flush()
			}
			got := r.searchIn(zone, "from="+tt.day+"&to="+tt.day)
			if want := []string{"first", "last"}; !slices.Equal(got, want) {
				t.Errorf("got %v, want %v (day is %v to %v)", got, want, first, last)
			}
		})
	}
}

func TestFlightAcrossMidnightMatchesBothDays(t *testing.T) {
	t.Parallel()
	r := open(t)
	r.now = time.Date(2026, 1, 1, 23, 50, 0, 0, time.UTC)
	r.record(aircraft.Aircraft{Hex: "a1"})
	r.after(20*time.Minute, aircraft.Aircraft{Hex: "a1"})
	r.flush()
	for params, want := range map[string]int{
		"to=2025-12-31": 0, "from=2026-01-01&to=2026-01-01": 1, "from=2026-01-02&to=2026-01-02": 1,
		"from=2026-01-01&to=2026-01-02": 1, "from=2026-01-03": 0,
		"from=2026-01-02T00:10:00Z": 1, "from=2026-01-02T00:10:01Z": 0,
	} {
		if got := len(r.search(params).Flights); got != want {
			t.Errorf("%s: %d flights, want %d", params, got, want)
		}
	}
}

// Every combination of filters returns what the single filters have in common.
func TestCombinedFiltersIntersect(t *testing.T) {
	t.Parallel()
	r := open(t)
	for i := range 64 {
		a := aircraft.Aircraft{Hex: fmt.Sprintf("a%05d", i)}
		if i&1 != 0 {
			a = north(a.Hex, 50)
		}
		if i&2 != 0 {
			a.Altitude = ptr(20000.0)
		}
		if i&4 != 0 {
			a.Emergency = aircraft.EmergencyHijack
		}
		if i&8 != 0 {
			a.Flight = "TEST1"
		}
		r.now = t0.Add(time.Duration(i>>4) * 24 * time.Hour)
		r.record(a)
		r.flush()
	}
	filters := []string{"q=test", "from=2026-01-02", "to=2026-01-03", "min_alt=10000", "max_alt=30000", "min_nm=25", "emergency=1"}
	ids := func(params string) []int64 {
		ids := r.pages(params, 200)
		slices.Sort(ids)
		return ids
	}
	single := make([][]int64, len(filters))
	for i, f := range filters {
		single[i] = ids(f)
	}
	all := ids("")
	for mask := range 1 << len(filters) {
		var params []string
		want := slices.Clone(all)
		for i, f := range filters {
			if mask&(1<<i) != 0 {
				params = append(params, f)
				want = slices.DeleteFunc(want, func(id int64) bool { return !slices.Contains(single[i], id) })
			}
		}
		for _, sort := range []string{"time", "distance", "altitude"} {
			query := strings.Join(append(params, "sort="+sort), "&")
			got := r.pages(query, 7)
			slices.Sort(got)
			if !slices.Equal(got, want) {
				t.Errorf("%s: %v, want %v", query, got, want)
			}
		}
	}
}

func TestGroundFlightHasAKnownAltitude(t *testing.T) {
	t.Parallel()
	r := open(t)
	r.record(aircraft.Aircraft{Hex: "ground", OnGround: true}, aircraft.Aircraft{Hex: "unknown"})
	r.flush()
	for _, params := range []string{"min_alt=0", "max_alt=0", "min_alt=-1&max_alt=1"} {
		if got := hexes(r.search(params)); !slices.Equal(got, []string{"ground"}) {
			t.Errorf("%s: %v", params, got)
		}
	}
	for _, params := range []string{"min_alt=-1e12", "max_alt=1e12", "min_nm=-1e12"} {
		if got := hexes(r.search(params)); slices.Contains(got, "unknown") {
			t.Errorf("%s matches unknown values: %v", params, got)
		}
	}
}

func TestPagingWhileFlightsAreRecorded(t *testing.T) {
	t.Parallel()
	for _, sort := range []string{"time", "distance", "altitude"} {
		r := open(t)
		add := func(prefix string, n int) {
			for i := range n {
				a := north(fmt.Sprintf("%s%d", prefix, i), float64(10+10*(i%3)))
				a.Altitude = ptr(float64(1000 * (i % 3)))
				r.record(a, aircraft.Aircraft{Hex: prefix + "u" + a.Hex})
			}
			r.flush()
		}
		add("old", 6)
		var seen []string
		next := ""
		for round := range 50 {
			page := r.search("sort=" + sort + "&limit=5&cursor=" + next)
			seen = append(seen, hexes(page)...)
			if next = page.Next; next == "" {
				break
			}
			if round < 2 {
				r.now = r.now.Add(time.Minute)
				add(fmt.Sprintf("new%d", round), 3)
			}
		}
		old := 0
		for _, hex := range seen {
			if strings.HasPrefix(hex, "old") {
				old++
			}
		}
		slices.Sort(seen)
		if old != 12 || len(slices.Compact(seen)) != len(seen) {
			t.Errorf("%s: %d of 12 old flights, %v", sort, old, seen)
		}
	}
}

func TestDamagedCursor(t *testing.T) {
	t.Parallel()
	encode := base64.RawURLEncoding.EncodeToString
	for _, text := range []string{"", " ", "time", "time 1", "time 1 2 3", "time  1", "time 1 1.5", "time 1 99999999999999999999",
		"time NaN 1", "time +Inf 1", "time -Inf 1", "other 1 1"} {
		values := url.Values{"cursor": {encode([]byte(text))}}
		if text == "" {
			values = url.Values{"cursor": {"A"}}
		}
		if _, err := history.ParseQuery(values, time.UTC); !errors.Is(err, history.ErrBadQuery) {
			t.Errorf("cursor %q: %v, want ErrBadQuery", text, err)
		}
	}
}

func TestSearchText(t *testing.T) {
	t.Parallel()
	r := open(t)
	a := aircraft.Aircraft{Hex: "abc123", Flight: "TE ST-12"}
	r.record(a, aircraft.Aircraft{Hex: "def456"})
	r.flush()
	if err := r.s.SaveAircraft(context.Background(), "abc123", []byte(`{"registration":"N 99-ZZ"}`), t0); err != nil {
		t.Fatal(err)
	}
	for q, want := range map[string]int{
		"test12": 1, "  t-e-s-t ": 1, "TEST123": 0, "ABC-1 23": 1, "abc1234": 0, "n99zz": 1, "n-99-z": 1, "99zz": 0,
		" - ": 2, "": 2, `"`: 0, `'; DROP TABLE flights; --`: 0, "test_": 0, "test%": 0, "a?c": 0, "[a]": 0, "\xff": 0,
		strings.Repeat("é", 32): 0,
	} {
		if got := len(r.search("q=" + url.QueryEscape(q)).Flights); got != want {
			t.Errorf("q=%q: %d flights, want %d", q, got, want)
		}
	}
	for _, q := range []string{strings.Repeat("é", 33), strings.Repeat(" ", 33)} {
		if _, err := history.ParseQuery(url.Values{"q": {q}}, time.UTC); !errors.Is(err, history.ErrBadQuery) {
			t.Errorf("q=%q: %v", q, err)
		}
	}
}

func TestFarthestContactAfterItsFlightWasPruned(t *testing.T) {
	t.Parallel()
	r := open(t, retention(30, 365))
	r.record(north("a1", 50))
	r.flush()
	id := r.report().Farthest.FlightID
	if id == nil {
		t.Fatal("no flight_id")
	}
	// The same aircraft returns after the retention period.
	r.after(31*24*time.Hour, north("a1", 10))
	r.flush()
	report := r.report()
	if report.Farthest == nil || report.Farthest.NM != 50 || report.Farthest.FlightID != nil {
		t.Errorf("%s", asJSON(t, report))
	}
	if _, err := r.s.Flight(context.Background(), *id); !errors.Is(err, history.ErrNotFound) {
		t.Errorf("pruned flight: %v", err)
	}
}
