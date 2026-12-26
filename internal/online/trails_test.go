package online

import (
	"errors"
	"strconv"
	"testing"
	"time"

	"adsb-explorer/internal/feed"
)

func (r *rig) answerWith(after time.Duration, list ...Aircraft) {
	r.src.mu.Lock()
	r.src.list = list
	r.src.mu.Unlock()
	r.clock.add(after)
	r.get()
}

func TestTrails(t *testing.T) {
	t.Parallel()
	r := newRig(t, 500)
	if got := r.Trails(nil); got == nil || len(got) != 0 || r.src.calls.Load() != 0 {
		t.Fatalf("%v, %d requests", got, r.src.calls.Load())
	}
	alt, heading := 12000.0, 359.7
	at := func(lat, age float64) Aircraft {
		return Aircraft{Hex: "abc123", Lat: lat, Lon: 20.7, SeenPos: age, Altitude: &alt, Track: &heading}
	}
	far := Aircraft{Hex: "abc999", Lat: 12.5, Lon: 20.7}
	r.answerWith(0, at(10.1, 2), far)
	r.answerWith(10*time.Second, at(10.2, 1))
	r.answerWith(10*time.Second, at(10.2, 0))  // same position
	r.answerWith(10*time.Second, at(10.1, 32)) // an old one again
	r.answerWith(10*time.Second, at(10.3, 60)) // older than the last point
	r.answerWith(10*time.Second, at(10.4, 0))

	got := r.Trails(nil)
	points := got["abc123"]
	if len(got) != 1 || len(points) != 3 || points[0].T != t0.Unix()-2 || points[1].T != t0.Unix()+9 ||
		points[2].Lat != 10.4 || *points[0].Alt != alt || *points[0].Track != 0 {
		t.Fatalf("%+v", got)
	}

	// Missing from an answer: not served, but not forgotten.
	r.answerWith(10 * time.Second)
	if got := r.Trails(nil); len(got) != 0 {
		t.Errorf("absent: %v", got)
	}
	r.answerWith(10*time.Second, at(10.5, 0))
	if got := r.Trails(nil)["abc123"]; len(got) != 4 {
		t.Errorf("back: %v", got)
	}

	// Failing and pausing leave what is still valid; age removes it.
	r.src.set(errors.New("down"))
	r.clock.add(2 * time.Minute)
	r.get()
	calls := r.src.calls.Load()
	if got := r.Trails(nil)["abc123"]; len(got) != 2 {
		t.Errorf("after 2 minutes: %v", got)
	}
	r.clock.add(55 * time.Second)
	if got := r.Trails(nil)["abc123"]; len(got) != 1 || got[0].Lat != 10.5 {
		t.Errorf("after 3 minutes: %v", got)
	}
	r.clock.add(10 * time.Second)
	if got := r.Trails(nil); len(got) != 0 || r.src.calls.Load() != calls {
		t.Errorf("expired: %v", got)
	}
}

func TestTrailAgeBoundaries(t *testing.T) {
	t.Parallel()
	r := newRig(t, 500)
	near := func(hex string, lat float64) Aircraft { return Aircraft{Hex: hex, Lat: lat, Lon: 20.7} }
	r.answerWith(0, near("abc123", 10.1), near("def456", 10.1))
	r.answerWith(time.Minute, near("abc123", 10.2), near("def456", 10.2))
	own := map[string]bool{"def456": true, "000000": true}
	counts := func(when string, other, long int) {
		t.Helper()
		got := r.Trails(own)
		if len(got["abc123"]) != other || len(got["def456"]) != long || len(got) != min(other, 1)+min(long, 1) {
			t.Errorf("%s: %v", when, got)
		}
	}
	r.clock.add(2 * time.Minute)
	counts("first point 3 minutes old", 2, 2)
	r.clock.add(time.Second)
	counts("past 3 minutes", 1, 2)
	r.clock.add(time.Minute)
	counts("all past 3 minutes", 0, 2)
	r.clock.add(6*time.Minute - time.Second)
	counts("first point 10 minutes old", 0, 2)
	r.clock.add(time.Second)
	counts("past 10 minutes", 0, 1)
	r.clock.add(time.Minute)
	counts("all past 10 minutes", 0, 0)
	if len(r.trails) != 0 {
		t.Errorf("still kept: %v", r.trails)
	}
}

func TestLowAircraftWithOldPositions(t *testing.T) {
	t.Parallel()
	r := newRig(t, 500)
	craft := func(hex string, alt, age float64) Aircraft {
		a := Aircraft{Hex: hex, Lat: 10.2, Lon: 20.7, SeenPos: age}
		if alt >= -1000 {
			a.Altitude = &alt
		}
		return a
	}
	const unknown = -9999
	r.answerWith(0,
		craft("000001", 999, 20), craft("000002", 999, 20.1), craft("000003", 1000, 60),
		craft("000004", unknown, 60), craft("000005", -50, 21), craft("000006", 500, 1))
	hexes := func(got Response) (out string) {
		for _, a := range got.Aircraft {
			out += a.Hex[5:]
		}
		return out
	}
	r.mu.Lock()
	first := r.answer(r.clock.Now())
	r.mu.Unlock()
	// 3 and 4 are exactly 60 s old; 2 and 5 are low and over 20 s.
	if got := hexes(first); got != "1346" {
		t.Errorf("listed %s", got)
	}
	// Between answers only the 60 s rule counts, also for low aircraft.
	r.mu.Lock()
	later := r.answer(r.clock.Now().Add(39 * time.Second))
	r.mu.Unlock()
	if got := hexes(later); got != "16" {
		t.Errorf("39 s later %s", got)
	}
}

func TestTrailsAreBounded(t *testing.T) {
	t.Parallel()
	r := newRig(t, 500)
	r.mu.Lock()
	defer r.mu.Unlock()
	for i := range feed.TrailMaxPoints + 10 {
		r.list = []Aircraft{{Hex: "abc123", Lat: float64(i) / 1000}}
		r.extendTrails(t0.Add(time.Duration(i) * time.Second))
	}
	if n := len(r.trails["abc123"]); n > feed.TrailMaxPoints {
		t.Errorf("%d points", n)
	}
	r.list = nil
	for i := range maxTrails + 10 {
		r.list = append(r.list, Aircraft{Hex: strconv.Itoa(i)})
	}
	r.extendTrails(t0.Add(time.Hour))
	if len(r.trails) != maxTrails {
		t.Errorf("%d trails", len(r.trails))
	}
}
