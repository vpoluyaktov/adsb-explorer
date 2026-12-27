package history_test

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"adsb-explorer/internal/aircraft"
	"adsb-explorer/internal/history"
)

// at is an aircraft at a synthetic position; step moves it north.
func at(hex string, step int) aircraft.Aircraft {
	lat, lon, age, alt := 10+float64(step)/1000, 20.0, 0.0, 3000+float64(step)*300
	return aircraft.Aircraft{Hex: hex, Lat: &lat, Lon: &lon, SeenPos: &age, Altitude: &alt}
}

// fly records one position every 10 s, from t0+from to t0+to seconds.
func (r *rig) fly(hex string, from, to int) {
	r.t.Helper()
	for s := from; s <= to; s += 10 {
		r.now = t0.Add(time.Duration(s) * time.Second)
		r.record(at(hex, s/10))
	}
}

func (r *rig) replay(from, to int) history.Replay {
	r.t.Helper()
	got, err := r.s.Replay(context.Background(), t0.Add(time.Duration(from)*time.Second), t0.Add(time.Duration(to)*time.Second))
	if err != nil {
		r.t.Fatal(err)
	}
	return got
}

// times lists the point times after t0 of each flight.
func times(got history.Replay) string {
	var out []string
	for _, f := range got.Flights {
		var list []int64
		for _, p := range f.Points {
			list = append(list, p.T-t0.Unix())
		}
		out = append(out, fmt.Sprint(f.Hex, list))
	}
	return strings.Join(out, " ")
}

func TestReplayRangeEdges(t *testing.T) {
	t.Parallel()
	// The same must come out of memory, the database, and both together.
	for _, flushedUpTo := range []int{-1, 30, 100} {
		r := open(t)
		r.fly("abc123", 0, min(100, max(flushedUpTo, 0)))
		if flushedUpTo >= 0 {
			r.flush()
		}
		r.fly("abc123", max(flushedUpTo, 0)+10, 100)
		for _, tt := range []struct {
			from, to int
			want     string
		}{
			{30, 60, "abc123[20 30 40 50 60]"},
			{25, 55, "abc123[20 30 40 50 60]"},
			{0, 20, "abc123[0 10 20]"},
			{90, 200, "abc123[80 90 100]"},
			{100, 101, "abc123[90 100]"},
			{41, 49, ""},
			{101, 200, ""},
			{-100, 0, ""},
		} {
			got := r.replay(tt.from, tt.to)
			if got.Flights == nil || times(got) != tt.want {
				t.Errorf("flushed to %d, %d-%d: %q, want %q", flushedUpTo, tt.from, tt.to, times(got), tt.want)
			}
		}
	}
}

func TestReplayNeighborsGiveEveryPointOnce(t *testing.T) {
	t.Parallel()
	r := open(t)
	r.fly("abc123", 0, 300)
	r.flush()
	r.fly("abc123", 310, 600)
	whole := r.replay(0, 700).Flights[0].Points
	seen := map[int64]bool{}
	for from := 0; from < 700; from += 70 {
		for _, f := range r.replay(from, from+70).Flights {
			for _, p := range f.Points {
				seen[p.T] = true
			}
		}
	}
	if len(seen) != len(whole) || len(whole) != 61 {
		t.Errorf("%d joined, %d whole", len(seen), len(whole))
	}
}

func TestReplayFlights(t *testing.T) {
	t.Parallel()
	r := open(t)
	if got := r.replay(0, 3600); got.Flights == nil || len(got.Flights) != 0 {
		t.Fatalf("empty database: %+v", got)
	}
	silent := aircraft.Aircraft{Hex: "cccccc"}
	first := at("bbbbbb", 1)
	first.Flight, first.Emergency = "TEST123", "general"
	r.record(first, silent)
	r.now = t0.Add(10 * time.Second)
	r.record(at("aaaaaa", 2), silent)
	if err := r.s.SaveAircraft(context.Background(), "aaaaaa", []byte(`{"registration":"N00000","icao_type":"B39M"}`), t0); err != nil {
		t.Fatal(err)
	}
	check := func(written bool) {
		t.Helper()
		got := r.replay(0, 60)
		if times(got) != "bbbbbb[0] aaaaaa[10]" {
			t.Fatalf("written %t: %s", written, times(got))
		}
		b, a := got.Flights[0], got.Flights[1]
		if b.Flight != "TEST123" || b.Emergency != "general" || b.Source != "receiver" || a.Registration != "N00000" ||
			a.Type != "B39M" || (b.ID != 0) != written || got.Settled {
			t.Errorf("written %t: %+v %+v", written, b, a)
		}
	}
	check(false)
	r.flush()
	check(true)
	if got := asJSON(t, r.replay(0, 5).Flights[0].Points); got != fmt.Sprintf("[[%d,10.001,20,3300,null]]", t0.Unix()) {
		t.Error(got)
	}

	// Settled once it is well in the past and the flights are over.
	r.now = t0.Add(time.Hour)
	r.flush()
	if !r.replay(0, 60).Settled {
		t.Error("an old range is not settled")
	}
	if r.replay(0, 3600).Settled {
		t.Error("a range reaching to now is settled")
	}
}

func TestActivity(t *testing.T) {
	t.Parallel()
	r := open(t)
	activity := func(from, to time.Time) history.Activity {
		t.Helper()
		got, err := r.s.Activity(context.Background(), from, to)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := activity(t0, t0.Add(10*time.Minute)); got.First != nil || got.Last != nil || got.Step != 300 ||
		!reflect.DeepEqual(got.Counts, []int{0, 0}) {
		t.Errorf("empty: %+v", got)
	}
	r.fly("aaaaaa", 0, 290)
	r.now = t0.Add(300 * time.Second)
	r.record(aircraft.Aircraft{Hex: "cccccc"}) // no position, still reception
	r.flush()
	r.fly("aaaaaa", 300, 650) // not written
	r.fly("bbbbbb", 900, 900)
	got := activity(t0, t0.Add(21*time.Minute))
	if !reflect.DeepEqual(got.Counts, []int{1, 2, 1, 1, 0}) || !got.First.Equal(t0) || !got.Last.Equal(t0.Add(900*time.Second)) {
		t.Errorf("%+v %v %v", got.Counts, got.First, got.Last)
	}
}

// Days of 23 and 25 hours, and a flight across the local midnight.
func TestReplayAcrossMidnightAndClockChanges(t *testing.T) {
	t.Parallel()
	zone, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	for _, day := range []struct {
		date  time.Time
		hours int
	}{{time.Date(2026, 3, 8, 0, 0, 0, 0, zone), 23}, {time.Date(2026, 11, 1, 0, 0, 0, 0, zone), 25}} {
		next := day.date.AddDate(0, 0, 1)
		if next.Sub(day.date) != time.Duration(day.hours)*time.Hour {
			t.Fatalf("%v has %v", day.date, next.Sub(day.date))
		}
		r := open(t, func(o *history.Options) { o.TimeZone = zone })
		for s := -30; s <= 30; s += 10 {
			r.now = next.Add(time.Duration(s) * time.Second)
			r.record(at("abc123", s/10+3))
		}
		r.flush()
		got, err := r.s.Activity(context.Background(), day.date, next)
		if err != nil || len(got.Counts) != day.hours*12 || got.Counts[len(got.Counts)-1] != 1 || got.Counts[0] != 0 {
			t.Errorf("%d h: %d counts %v", day.hours, len(got.Counts), err)
		}
		before, err := r.s.Replay(context.Background(), next.Add(-time.Hour), next)
		if err != nil || len(before.Flights) != 1 || len(before.Flights[0].Points) != 4 {
			t.Errorf("before midnight: %+v %v", before.Flights, err)
		}
		after, err := r.s.Replay(context.Background(), next, next.Add(time.Hour))
		if err != nil || len(after.Flights) != 1 || len(after.Flights[0].Points) != 5 {
			t.Errorf("after midnight: %+v %v", after.Flights, err)
		}
	}
}

// The recorder keeps writing while ranges are read, and nothing gets lost.
func TestReplayWhileRecording(t *testing.T) {
	t.Parallel()
	r := open(t)
	r.fly("abc123", 0, 100)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 50 {
			got, err := r.s.Replay(context.Background(), t0, t0.Add(101*time.Second))
			if err != nil || len(got.Flights) != 1 || len(got.Flights[0].Points) != 11 {
				t.Errorf("%s %v", times(got), err)
				return
			}
		}
	}()
	for range 50 {
		r.flush()
	}
	<-done
}

func TestReplayDays(t *testing.T) {
	t.Parallel()
	zone, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	r := open(t, func(o *history.Options) { o.TimeZone = zone })
	days := func() history.Days {
		t.Helper()
		got, err := r.s.Days(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := days(); got.Days == nil || len(got.Days) != 0 || got.First != nil || got.Last != nil {
		t.Fatalf("empty: %+v", got)
	}
	record := func(when time.Time, a aircraft.Aircraft) {
		r.now = when
		r.record(a)
	}
	// The days the clocks change, 23 and 25 hours long.
	spring, autumn := time.Date(2026, 3, 8, 0, 0, 0, 0, zone), time.Date(2026, 11, 1, 0, 0, 0, 0, zone)
	record(spring.Add(-time.Second), aircraft.Aircraft{Hex: "cccccc"}) // no position: 7 March is not listed
	record(spring, at("aaaaaa", 1))
	record(spring.AddDate(0, 0, 1).Add(-time.Second), at("bbbbbb", 1))
	r.flush()
	first := autumn.AddDate(0, 0, 1).Add(-10 * time.Second)
	record(first, at("dddddd", 1))
	r.flush()
	record(first.Add(20*time.Second), at("dddddd", 2)) // across midnight, not written
	record(autumn.AddDate(0, 0, 3), aircraft.Aircraft{Hex: "eeeeee"})
	check := func() {
		t.Helper()
		got := days()
		if !reflect.DeepEqual(got.Days, []string{"2026-03-08", "2026-11-01", "2026-11-02"}) ||
			!got.First.Equal(spring) || !got.Last.Equal(first.Add(20*time.Second)) {
			t.Errorf("%v %v %v", got.Days, got.First, got.Last)
		}
	}
	check()
	r.flush()
	check()
}
