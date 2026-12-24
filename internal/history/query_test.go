package history_test

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"reflect"
	"slices"
	"testing"
	"time"

	"adsb-explorer/internal/aircraft"
	"adsb-explorer/internal/history"
)

func (r *rig) search(params string) history.Page {
	r.t.Helper()
	values, err := url.ParseQuery(params)
	if err != nil {
		r.t.Fatal(err)
	}
	q, err := history.ParseQuery(values, time.UTC)
	if err != nil {
		r.t.Fatalf("%s: %v", params, err)
	}
	page, err := r.s.Search(context.Background(), q)
	if err != nil {
		r.t.Fatalf("%s: %v", params, err)
	}
	return page
}

func hexes(page history.Page) []string {
	out := []string{}
	for _, f := range page.Flights {
		out = append(out, f.Hex)
	}
	return out
}

// searchRig holds three flights on three days:
// aaa111 TEST123 1 Jan, 1000-9000 ft, 10-20 nm;
// bbb222 OTHER9 2 Jan, 30000 ft, 100 nm, emergency;
// ccc333 3 Jan, nothing known but the address.
func searchRig(t *testing.T) *rig {
	r := open(t)
	a := north("aaa111", 10)
	a.Flight, a.Altitude = "TEST123", ptr(1000.0)
	r.record(a)
	a = north("aaa111", 20)
	a.Altitude = ptr(9000.0)
	r.after(10*time.Minute, a)
	b := north("bbb222", 100)
	b.Flight, b.Altitude, b.Emergency = "OTHER9", ptr(30000.0), aircraft.EmergencyGeneral
	r.after(24*time.Hour-10*time.Minute, b)
	r.after(24*time.Hour, aircraft.Aircraft{Hex: "ccc333"})
	r.flush()
	if err := r.s.SaveAircraft(context.Background(), "aaa111",
		[]byte(`{"registration":"N-12 3AB","icao_type":"B39M"}`), t0); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestFlightShape(t *testing.T) {
	t.Parallel()
	r := searchRig(t)
	want := `{"flights":[{"id":1,"hex":"aaa111","flight":"TEST123","registration":"N-12 3AB","type":"B39M",` +
		`"first":"2026-01-01T12:00:00Z","last":"2026-01-01T12:10:00Z","min_alt":1000,"max_alt":9000,` +
		`"min_nm":10,"max_nm":20,"emergency":"","points":2}],"next":"","recording":true}`
	if got := asJSON(t, r.search("q=aaa")); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	// Unknown values are omitted.
	want = `{"flights":[{"id":3,"hex":"ccc333","first":"2026-01-03T12:00:00Z","last":"2026-01-03T12:00:00Z",` +
		`"emergency":"","points":0}],"next":"","recording":true}`
	if got := asJSON(t, r.search("q=ccc")); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if got := asJSON(t, open(t).search("")); got != `{"flights":[],"next":"","recording":true}` {
		t.Errorf("empty: %s", got)
	}
}

func TestSearchAndFilters(t *testing.T) {
	t.Parallel()
	r := searchRig(t)
	all, a, b := []string{"ccc333", "bbb222", "aaa111"}, []string{"aaa111"}, []string{"bbb222"}
	none := []string{}
	tests := map[string][]string{
		"":             all,
		"q=test":       a,
		"q=Te+St-1":    a,
		"q=EST1":       none, // beginning only
		"q=AAA1":       a,
		"q=bbb222":     b,
		"q=n123":       a,
		"q=N-123ab":    a,
		"q=123":        none,
		"q=%25":        none, // no wildcards from input
		"q=_":          none,
		"q=t_st":       none,
		"q=te%25":      none,
		"q=*":          none,
		"q=%27":        none,
		"q=%27+OR+1=1": none,
		"q=%00":        none,
		"q=B39M":       none, // the type is not searched

		"min_alt=9000":                  []string{"bbb222", "aaa111"},
		"min_alt=9001":                  b,
		"max_alt=1000":                  a,
		"max_alt=999":                   none,
		"min_alt=5000&max_alt=6000":     a, // the altitude range overlaps
		"min_alt=-2000":                 []string{"bbb222", "aaa111"},
		"max_alt=100000":                []string{"bbb222", "aaa111"},
		"min_nm=20":                     []string{"bbb222", "aaa111"},
		"min_nm=20.1":                   b,
		"min_nm=-5":                     []string{"bbb222", "aaa111"},
		"emergency=1":                   b,
		"emergency=0":                   all,
		"from=2026-01-02":               []string{"ccc333", "bbb222"},
		"to=2026-01-02":                 []string{"bbb222", "aaa111"},
		"from=2026-01-02&to=2026-01-02": b,
		"from=2026-01-01T12:05:00Z&to=2026-01-01T12:06:00Z":        a, // inside the flight
		"from=2026-01-01T12:10:00Z&to=2026-01-01T13:00:00Z":        a, // touching its end
		"to=2026-01-01T12:00:00Z":                                  a,
		"to=2026-01-01T11:59:59Z":                                  none,
		"from=2026-01-01T13:00:00%2B01:00&to=2026-01-01T12:00:00Z": a,
		"from=2026-01-03&to=2026-01-01":                            none,
		"q=test&min_alt=9001":                                      none,
		"q=other&emergency=1&min_nm=50&from=2026-01-02":            b,
		"unknown=1": all,
	}
	for params, want := range tests {
		if got := hexes(r.search(params)); !slices.Equal(got, want) {
			t.Errorf("%q: %v, want %v", params, got, want)
		}
	}
}

func TestSortOrders(t *testing.T) {
	t.Parallel()
	r := searchRig(t)
	for sort, want := range map[string][]string{
		"time":     {"ccc333", "bbb222", "aaa111"},
		"distance": {"bbb222", "aaa111", "ccc333"},
		"altitude": {"bbb222", "aaa111", "ccc333"},
	} {
		if got := hexes(r.search("sort=" + sort)); !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", sort, got, want)
		}
	}
}

func TestDatesAreDaysInTheServersZone(t *testing.T) {
	t.Parallel()
	zone := time.FixedZone("test", -5*3600)
	q, err := history.ParseQuery(url.Values{"from": {"2026-01-02"}, "to": {"2026-01-02"}}, zone)
	if err != nil {
		t.Fatal(err)
	}
	from := time.Date(2026, 1, 2, 5, 0, 0, 0, time.UTC)
	if !q.From.Equal(from) || !q.To.Equal(from.Add(24*time.Hour-time.Second)) {
		t.Errorf("from %v to %v", q.From.UTC(), q.To.UTC())
	}
}

func TestInvalidParameters(t *testing.T) {
	t.Parallel()
	cursor := func(s string) string { return "cursor=" + base64.RawURLEncoding.EncodeToString([]byte(s)) }
	for _, params := range []string{
		"sort=hex", "sort=TIME", "sort=first+desc",
		"from=yesterday", "from=2026-13-01", "from=2026-1-1", "to=2026-01-01T12:00:00", "to=1767268800",
		"min_alt=high", "max_alt=1,5", "min_nm=NaN", "min_alt=Inf", "max_alt=-Inf",
		"emergency=2", "emergency=true",
		"limit=0", "limit=-1", "limit=201", "limit=abc", "limit=1.5",
		"cursor=%21%21", cursor("nonsense"), cursor("time x 1"), cursor("time 1 x"),
		cursor("distance 1 1"), // of another sort order
		"q=" + url.QueryEscape("123456789012345678901234567890123"),
	} {
		values, err := url.ParseQuery(params)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := history.ParseQuery(values, time.UTC); !errors.Is(err, history.ErrBadQuery) {
			t.Errorf("%q: %v, want ErrBadQuery", params, err)
		}
	}
	for _, params := range []string{"limit=1", "limit=200", "q=12345678901234567890123456789012"} {
		values, err := url.ParseQuery(params)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := history.ParseQuery(values, time.UTC); err != nil {
			t.Errorf("%q: %v", params, err)
		}
	}
}

// pages follows the cursors and returns the ids in the order received.
func (r *rig) pages(params string, limit int) []int64 {
	r.t.Helper()
	var ids []int64
	next := ""
	for range 100 {
		page := r.search(fmt.Sprintf("%s&limit=%d&cursor=%s", params, limit, next))
		if len(page.Flights) > limit {
			r.t.Fatalf("%d flights, limit %d", len(page.Flights), limit)
		}
		for _, f := range page.Flights {
			ids = append(ids, f.ID)
		}
		if next = page.Next; next == "" {
			return ids
		}
	}
	r.t.Fatal("paging does not end")
	return nil
}

func TestPagingHasNoDuplicatesOrGaps(t *testing.T) {
	t.Parallel()
	r := open(t)
	// Many equal sort keys: same start time, distance and altitude, and unknowns.
	for group := range 4 {
		var list []aircraft.Aircraft
		for i := range 6 {
			a := aircraft.Aircraft{Hex: fmt.Sprintf("a%d%d", group, i)}
			if i < 4 {
				a = north(a.Hex, float64(10*(i/2)+10))
				a.Altitude = ptr(float64(1000 * (i / 2)))
			}
			list = append(list, a)
		}
		r.record(list...)
		r.now = r.now.Add(time.Hour)
	}
	r.flush()
	for _, sort := range []string{"time", "distance", "altitude"} {
		whole := r.pages("sort="+sort, 200)
		sorted := slices.Clone(whole)
		slices.Sort(sorted)
		if len(whole) != 24 || len(slices.Compact(sorted)) != 24 {
			t.Fatalf("%s: %v", sort, whole)
		}
		for _, limit := range []int{1, 5, 8, 23, 24} {
			if got := r.pages("sort="+sort, limit); !reflect.DeepEqual(got, whole) {
				t.Errorf("%s, limit %d: %v, want %v", sort, limit, got, whole)
			}
		}
	}
}

func TestNewFlightsDoNotShiftLaterPages(t *testing.T) {
	t.Parallel()
	r := open(t)
	for i := range 6 {
		r.after(time.Hour, aircraft.Aircraft{Hex: fmt.Sprintf("a%d", i)})
	}
	r.flush()
	first := r.search("limit=3")
	r.after(time.Hour, aircraft.Aircraft{Hex: "new"})
	r.flush()
	second := r.search("limit=3&cursor=" + first.Next)
	if got := append(hexes(first), hexes(second)...); !slices.Equal(got, []string{"a5", "a4", "a3", "a2", "a1", "a0"}) {
		t.Errorf("%v", got)
	}
}

func TestDefaultLimit(t *testing.T) {
	t.Parallel()
	r := open(t)
	var list []aircraft.Aircraft
	for i := range 51 {
		list = append(list, aircraft.Aircraft{Hex: fmt.Sprintf("a%02d", i)})
	}
	r.record(list...)
	r.flush()
	if page := r.search(""); len(page.Flights) != 50 || page.Next == "" {
		t.Errorf("%d flights, next %q", len(page.Flights), page.Next)
	}
}

func TestFlightWithTrack(t *testing.T) {
	t.Parallel()
	r := searchRig(t)
	got, err := r.s.Flight(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if got.Hex != "aaa111" || got.Registration != "N-12 3AB" || len(got.Track) != 2 || got.Track[0].T != t0.Unix() {
		t.Errorf("%s", asJSON(t, got))
	}
	for _, id := range []int64{0, -1, 999} {
		if _, err := r.s.Flight(context.Background(), id); !errors.Is(err, history.ErrNotFound) {
			t.Errorf("id %d: %v", id, err)
		}
	}
}

func TestFarthestContactLinksToItsFlight(t *testing.T) {
	t.Parallel()
	r := searchRig(t)
	report := r.report()
	if report.Farthest == nil || report.Farthest.FlightID == nil || *report.Farthest.FlightID != 2 {
		t.Errorf("%s", asJSON(t, report))
	}
}

func TestSearchOnClosedDatabase(t *testing.T) {
	t.Parallel()
	r := open(t)
	if err := r.s.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := r.s.Search(context.Background(), history.Query{}); err == nil {
		t.Error("Search: want error")
	}
	if _, err := r.s.Flight(context.Background(), 1); err == nil || errors.Is(err, history.ErrNotFound) {
		t.Errorf("Flight: %v", err)
	}
}

func TestFarthestLinksTheFlightInProgress(t *testing.T) {
	t.Parallel()
	r := open(t)
	r.record(north("a1", 50))
	r.flush()
	r.after(40*time.Second, north("a1", 60))
	report := r.report()
	if report.Farthest == nil || report.Farthest.NM < 59 || report.Farthest.FlightID == nil {
		t.Errorf("record not yet saved: %s", asJSON(t, report))
	}
	// A new flight that is not saved yet must not link to the earlier one.
	r.after(history.FlightGap + time.Minute) // writes, so the next one stays in memory
	r.after(10*time.Second, north("a1", 70))
	if report := r.report(); report.Farthest.FlightID != nil {
		t.Errorf("unsaved flight: %s", asJSON(t, report))
	}
}
