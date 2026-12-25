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
	if got := r.Trails(); got == nil || len(got) != 0 || r.src.calls.Load() != 0 {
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

	got := r.Trails()
	points := got["abc123"]
	if len(got) != 1 || len(points) != 3 || points[0].T != t0.Unix()-2 || points[1].T != t0.Unix()+9 ||
		points[2].Lat != 10.4 || *points[0].Alt != alt || *points[0].Track != 0 {
		t.Fatalf("%+v", got)
	}

	// Missing from an answer: not served, but not forgotten.
	r.answerWith(10 * time.Second)
	if got := r.Trails(); len(got) != 0 {
		t.Errorf("absent: %v", got)
	}
	r.answerWith(10*time.Second, at(10.5, 0))
	if got := r.Trails()["abc123"]; len(got) != 4 {
		t.Errorf("back: %v", got)
	}

	// Failing and pausing leave what is still valid; age removes it.
	r.src.set(errors.New("down"))
	r.clock.add(9 * time.Minute)
	r.get()
	calls := r.src.calls.Load()
	if got := r.Trails()["abc123"]; len(got) != 2 || got[0].Lat != 10.4 {
		t.Errorf("after 9 minutes: %v", got)
	}
	r.clock.add(2 * time.Minute)
	if got := r.Trails(); len(got) != 0 || len(r.trails) != 0 || r.src.calls.Load() != calls {
		t.Errorf("expired: %v", got)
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
