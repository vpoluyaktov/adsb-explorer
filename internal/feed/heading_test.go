package feed_test

import (
	"context"
	"testing"
	"time"

	"adsb-explorer/internal/aircraft"
	"adsb-explorer/internal/feed"
)

func TestTrackOnlyWhenCurrent(t *testing.T) {
	start := time.Unix(1767268800, 0)
	var frame aircraft.Frame
	f := feed.New(readFunc(func() (aircraft.Frame, error) { return frame, nil }), feed.Options{
		Clock: func() time.Time { return frame.Now },
	})
	lat := 10.0
	// poll reads a frame, sec seconds in, with a new position of the given age.
	poll := func(sec int, track, speed, seenPos float64, onGround bool) *int {
		t.Helper()
		lat += 0.01
		position, lon := lat, 20.0
		frame = aircraft.Frame{Now: start.Add(time.Duration(sec) * time.Second), Aircraft: []aircraft.Aircraft{{
			Hex: "a1", Lat: &position, Lon: &lon, Track: &track, Speed: &speed, SeenPos: &seenPos, OnGround: onGround,
		}}}
		f.Poll(context.Background())
		points := f.Trails()["a1"]
		got := f.Snapshot().Aircraft[0].CurrentTrack
		if last := points[len(points)-1].Track; (last == nil) != (got == nil) || (got != nil && *last != *got) {
			t.Errorf("trail %v, snapshot %v", last, got)
		}
		return got
	}
	check := func(what string, got *int, want int) {
		t.Helper()
		switch {
		case want < 0 && got != nil:
			t.Errorf("%s: %d, want none", what, *got)
		case want >= 0 && (got == nil || *got != want):
			t.Errorf("%s: %v, want %d", what, got, want)
		}
	}

	check("first sight may be old", poll(0, 90, 200, 0, false), -1)
	check("unchanged since", poll(1, 90, 200, 0, false), -1)
	check("track changed", poll(2, 91, 200, 0, false), 91)
	check("shortly after", poll(7, 91, 200, 0, false), 91)
	check("too long after", poll(8, 91, 200, 0, false), -1)
	check("speed changed", poll(9, 91, 201, 0, false), 91)
	check("rounded to north", poll(10, 359.6, 201, 0, false), 0)
	check("on the ground", poll(11, 10, 201, 0, true), -1)
	check("position much older", poll(12, 11, 201, 20, false), -1)
	// After a break in the frames a change could have happened at any time.
	check("after a break", poll(60, 45, 250, 0, false), -1)
}
