package feed_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"reflect"
	"strings"
	"testing"
	"time"

	"adsb-explorer/internal/aircraft"
	"adsb-explorer/internal/feed"
)

func at(hex string, lat, lon float64) aircraft.Aircraft {
	return aircraft.Aircraft{Hex: hex, Lat: &lat, Lon: &lon}
}

type rig struct {
	t     *testing.T
	clock *clock
	src   *source
	feed  *feed.Feed
}

func newRig(t *testing.T) *rig {
	c := &clock{now: t0}
	src := &source{}
	return &rig{t: t, clock: c, src: src, feed: feed.New(src, feed.Options{Clock: c.Now, Logger: quiet()})}
}

// poll publishes a fresh frame holding list, then advances the clock.
func (r *rig) poll(step time.Duration, list ...aircraft.Aircraft) {
	r.src.set(aircraft.Frame{Now: r.clock.Now(), Aircraft: list}, nil)
	r.feed.Poll(context.Background())
	r.clock.Advance(step)
}

func (r *rig) count(hex string) int { return len(r.feed.Trails()[hex]) }

func TestTrailsStartEmpty(t *testing.T) {
	r := newRig(t)
	if got := r.feed.Trails(); got == nil || len(got) != 0 {
		t.Errorf("Trails = %#v, want empty non-nil", got)
	}
}

func TestTrailAddsPointOnlyWhenPositionChanges(t *testing.T) {
	r := newRig(t)
	lat := 10.0
	steps := []struct {
		a    aircraft.Aircraft
		want int
	}{
		{aircraft.Aircraft{Hex: "a1"}, 0},
		{aircraft.Aircraft{Hex: "a1", Lat: &lat}, 0},
		{at("a1", 10, 20), 1},
		{at("a1", 10, 20), 1},
		{at("a1", 10.1, 20), 2},
		{at("a1", 10.1, 20.1), 3},
		{at("a1", 10, 20), 4}, // returning to an earlier position is a change
	}
	for i, s := range steps {
		r.poll(time.Second, s.a)
		if got := r.count("a1"); got != s.want {
			t.Fatalf("step %d: %d points, want %d", i, got, s.want)
		}
	}
}

func TestTrailPointValues(t *testing.T) {
	r := newRig(t)
	alt, age := 3850.0, 3.5
	a, ground, unknown := at("a1", 0, 0), at("g1", 1, 2), at("u1", 1, 2)
	a.Altitude, a.SeenPos = &alt, &age
	ground.OnGround = true
	r.poll(0, a, ground, unknown)
	trails := r.feed.Trails()
	p := trails["a1"][0]
	// now - seen_pos, in whole seconds.
	if p.T != t0.Add(-3500*time.Millisecond).Unix() || p.Lat != 0 || p.Lon != 0 || p.Alt == nil || *p.Alt != 3850 {
		t.Errorf("point %+v", p)
	}
	if g := trails["g1"][0]; g.Alt == nil || *g.Alt != 0 || g.T != t0.Unix() {
		t.Errorf("ground point %+v", g)
	}
	if u := trails["u1"][0]; u.Alt != nil {
		t.Errorf("unknown altitude %+v", u)
	}
}

func TestTrailAgeLimit(t *testing.T) {
	r := newRig(t)
	r.poll(time.Minute, at("a1", 1, 1))
	r.poll(0, at("a1", 2, 2))
	r.clock.Advance(9 * time.Minute) // first point is exactly 10 minutes old
	if got := r.count("a1"); got != 2 {
		t.Fatalf("at the limit: %d points", got)
	}
	r.clock.Advance(time.Second)
	if got := r.count("a1"); got != 1 {
		t.Fatalf("past the limit: %d points", got)
	}
	r.clock.Advance(time.Minute)
	if _, ok := r.feed.Trails()["a1"]; ok {
		t.Error("trail must disappear with its newest point")
	}
}

func TestTrailSurvivesSignalGapAndDecoderOutage(t *testing.T) {
	r := newRig(t)
	r.poll(5*time.Minute, at("a1", 1, 1))
	r.poll(time.Minute) // aircraft gone
	r.src.set(aircraft.Frame{}, errors.New("down"))
	r.feed.Poll(context.Background())
	if got := r.count("a1"); got != 1 {
		t.Fatalf("after gap: %d points", got)
	}
	r.poll(0, at("a1", 2, 2))
	if got := r.count("a1"); got != 2 {
		t.Errorf("after return: %d points", got)
	}
}

func TestStaleFrameAddsNoPoints(t *testing.T) {
	r := newRig(t)
	r.src.set(aircraft.Frame{Now: t0.Add(-time.Minute), Aircraft: []aircraft.Aircraft{at("a1", 1, 1)}}, nil)
	r.feed.Poll(context.Background())
	if got := r.count("a1"); got != 0 {
		t.Errorf("%d points from a stale frame", got)
	}
}

func TestTrailPointLimit(t *testing.T) {
	r := newRig(t)
	for i := range 600 {
		r.poll(time.Millisecond*500, at("a1", float64(i)/100, 1))
	}
	if got := r.count("a1"); got != 600 {
		t.Fatalf("%d points, want 600", got)
	}
	r.poll(0, at("a1", 6, 1))
	points := r.feed.Trails()["a1"]
	if len(points) != 600 || points[0].Lat != 0.01 || points[599].Lat != 6 {
		t.Errorf("len %d, first %v, last %v: the oldest point must go", len(points), points[0].Lat, points[len(points)-1].Lat)
	}
}

func TestTrailsReturnsACopy(t *testing.T) {
	r := newRig(t)
	r.poll(0, at("a1", 1, 1))
	got := r.feed.Trails()
	got["a1"][0].Lat = 99
	delete(got, "a1")
	if p := r.feed.Trails()["a1"]; len(p) != 1 || p[0].Lat != 1 {
		t.Errorf("internal state changed: %+v", p)
	}
}

func TestTrailsConcurrentReads(t *testing.T) {
	r := newRig(t)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 200 {
			for _, points := range r.feed.Trails() {
				_ = points[len(points)-1]
			}
		}
	}()
	for i := range 200 {
		r.poll(time.Second*7, at("a1", float64(i)/100, 1))
	}
	<-done
}

func TestSkippedEntriesAreLoggedOnTransitionsOnly(t *testing.T) {
	var logs bytes.Buffer
	src := &source{}
	f := feed.New(src, feed.Options{Clock: func() time.Time { return t0 }, Logger: slog.New(slog.NewTextHandler(&logs, nil))})
	poll := func(skipped int, err error) {
		src.set(aircraft.Frame{Now: t0, Skipped: skipped}, err)
		f.Poll(context.Background())
	}
	lines := func() int { return strings.Count(logs.String(), "\n") }
	poll(0, nil) // "data available"
	for _, step := range []struct{ skipped, lines int }{{0, 1}, {2, 2}, {2, 2}, {5, 2}, {0, 3}, {0, 3}, {1, 4}} {
		poll(step.skipped, nil)
		if lines() != step.lines {
			t.Fatalf("skipped=%d: %d log lines, want %d:\n%s", step.skipped, lines(), step.lines, &logs)
		}
		if !f.Snapshot().Decoder.OK {
			t.Fatal("skipped entries must not take the decoder down")
		}
	}
}

func TestLostAndReturnedAircraftKeepsItsTrail(t *testing.T) {
	r := newRig(t)
	r.poll(time.Second, at("a1", 1, 1))
	r.poll(time.Second, at("a1", 2, 2))
	before := r.feed.Trails()["a1"]
	r.poll(2 * time.Minute)                             // absent
	r.poll(2*time.Minute, aircraft.Aircraft{Hex: "a1"}) // present without position
	if got := r.feed.Trails()["a1"]; !reflect.DeepEqual(got, before) {
		t.Fatalf("while lost: %v, want %v", got, before)
	}
	r.poll(0, at("a1", 3, 3))
	got := r.feed.Trails()["a1"]
	if len(got) != 3 || !reflect.DeepEqual(got[:2], before) || got[2].Lat != 3 {
		t.Errorf("after return: %v", got)
	}
}

func TestRestoredTrailsContinue(t *testing.T) {
	r := newRig(t)
	now := t0.Unix()
	saved := map[string][]feed.Point{
		"a1":  {{T: now - 30, Lat: 2, Lon: 2}, {T: now - 60, Lat: 1, Lon: 1}},
		"old": {{T: now - 601, Lat: 9, Lon: 9}},
	}
	r.feed.RestoreTrails(saved)
	got := r.feed.Trails()
	if len(got) != 1 || len(got["a1"]) != 2 || got["a1"][0].Lat != 1 {
		t.Fatalf("restored %v", got)
	}
	r.poll(time.Second, at("a1", 2, 2)) // the last restored position again
	if got := r.feed.Trails()["a1"]; len(got) != 2 {
		t.Errorf("duplicated: %v", got)
	}
	r.poll(0, at("a1", 3, 3))
	if got := r.feed.Trails()["a1"]; len(got) != 3 || got[2].Lat != 3 {
		t.Errorf("not joined: %v", got)
	}
	if saved["a1"][0].Lat != 2 {
		t.Error("the caller's slice was reordered")
	}
}

func TestRestoredTrailsKeepTheLimit(t *testing.T) {
	r := newRig(t)
	points := make([]feed.Point, feed.TrailMaxPoints+5)
	for i := range points {
		points[i] = feed.Point{T: t0.Unix(), Lat: float64(i), Lon: 1}
	}
	r.feed.RestoreTrails(map[string][]feed.Point{"a1": points})
	if got := r.feed.Trails()["a1"]; len(got) != feed.TrailMaxPoints || got[0].Lat != 5 {
		t.Errorf("%d points, first %v", len(got), got[0].Lat)
	}
}
