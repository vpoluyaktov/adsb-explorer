package feed_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestHeadingRoundingAndWrap(t *testing.T) {
	for reported, want := range map[float64]int{0: 0, 0.4: 0, 0.5: 1, 359.4: 359, 359.5: 0, 359.6: 0, 360: 0, -0.4: 0, -1: 359} {
		r := newRig(t)
		a := at("a1", 10, 20)
		a.Track = ptr(180.0)
		r.poll(time.Second, a)
		b := at("a1", 10.01, 20)
		b.Track = &reported
		r.poll(time.Second, b)
		got := r.feed.Snapshot().Aircraft[0].CurrentTrack
		if got == nil || *got != want {
			t.Errorf("%v: %v, want %d", reported, got, want)
		}
	}
}

// An expired value that vanishes is no new message, and nothing is served for it.
func TestMissingOrStaleHeadingIsOmitted(t *testing.T) {
	r := newRig(t)
	lat := 10.0
	poll := func(step time.Duration, track, speed *float64) string {
		lat += 0.01
		a := at("a1", lat, 20)
		a.Track, a.Speed = track, speed
		r.poll(step, a)
		points := r.feed.Trails()["a1"]
		data, err := json.Marshal(points[len(points)-1])
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	omitted := func(what, got string) {
		t.Helper()
		if strings.Contains(got, "track") {
			t.Errorf("%s: %s", what, got)
		}
	}
	omitted("no track at all", poll(time.Second, nil, ptr(200.0)))
	omitted("speed alone", poll(time.Second, nil, ptr(201.0)))
	poll(6*time.Second, ptr(90.0), ptr(201.0))
	omitted("unchanged for too long", poll(time.Second, ptr(90.0), ptr(201.0)))
	omitted("unchanged after a long frame step", poll(time.Second, ptr(90.0), ptr(201.0)))
	omitted("track vanished", poll(time.Second, nil, ptr(201.0)))
	omitted("speed vanished", poll(time.Second, nil, nil))
}

func ptr[T any](v T) *T { return &v }
