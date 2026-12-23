package feed_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"adsb-explorer/internal/aircraft"
	"adsb-explorer/internal/config"
	"adsb-explorer/internal/feed"
)

var t0 = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

type clock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *clock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

type source struct {
	mu    sync.Mutex
	frame aircraft.Frame
	err   error
}

func (s *source) Read(context.Context) (aircraft.Frame, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.frame, s.err
}

func (s *source) set(f aircraft.Frame, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.frame, s.err = f, err
}

func frame(at time.Time, hexes ...string) aircraft.Frame {
	f := aircraft.Frame{Now: at, Aircraft: []aircraft.Aircraft{}}
	for _, h := range hexes {
		f.Aircraft = append(f.Aircraft, aircraft.Aircraft{Hex: h})
	}
	return f
}

func quiet() *slog.Logger { return slog.New(slog.DiscardHandler) }

func assertDown(t *testing.T, s feed.Snapshot) {
	t.Helper()
	if s.Decoder.OK || s.Decoder.Error == "" {
		t.Errorf("decoder = %+v, want down with a reason", s.Decoder)
	}
	if s.Aircraft == nil || len(s.Aircraft) != 0 {
		t.Errorf("aircraft = %#v, want empty array", s.Aircraft)
	}
}

func TestSnapshotBeforeFirstPoll(t *testing.T) {
	assertDown(t, feed.New(&source{}, feed.Options{Logger: quiet()}).Snapshot())
}

func TestStaleness(t *testing.T) {
	tests := []struct {
		name string
		age  time.Duration
		ok   bool
	}{
		{"fresh", 0, true},
		{"exactly 10s", 10 * time.Second, true},
		{"just over 10s", 10*time.Second + time.Millisecond, false},
		{"very old", time.Hour, false},
		{"slightly in the future", -time.Second, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := &clock{now: t0}
			f := feed.New(&source{frame: frame(t0.Add(-tt.age), "a1")}, feed.Options{Clock: c.Now, Logger: quiet()})
			f.Poll(context.Background())
			s := f.Snapshot()
			if !tt.ok {
				assertDown(t, s)
				return
			}
			if !s.Decoder.OK || s.Decoder.Error != "" || len(s.Aircraft) != 1 {
				t.Errorf("snapshot = %+v", s)
			}
		})
	}
}

// A dead decoder leaves the same file behind; it must go stale as time passes.
func TestUnchangedFileGoesStaleAndRecovers(t *testing.T) {
	c := &clock{now: t0}
	src := &source{frame: frame(t0, "a1")}
	var logs bytes.Buffer
	f := feed.New(src, feed.Options{Clock: c.Now, Logger: slog.New(slog.NewTextHandler(&logs, nil))})
	poll := func(n int) {
		for range n {
			f.Poll(context.Background())
			c.Advance(time.Second)
		}
	}
	lines := func() int { return strings.Count(logs.String(), "\n") }

	poll(11)
	if !f.Snapshot().Decoder.OK || lines() != 1 {
		t.Fatalf("ok=%v logs:\n%s", f.Snapshot().Decoder.OK, &logs)
	}
	poll(20)
	assertDown(t, f.Snapshot())
	if lines() != 2 {
		t.Errorf("state changes must be logged once, got:\n%s", &logs)
	}
	src.set(frame(c.Now(), "a1"), nil)
	poll(3)
	if !f.Snapshot().Decoder.OK || lines() != 3 {
		t.Errorf("ok=%v logs:\n%s", f.Snapshot().Decoder.OK, &logs)
	}
}

func TestReadErrorClearsAircraft(t *testing.T) {
	src := &source{frame: frame(t0, "a1")}
	f := feed.New(src, feed.Options{Clock: func() time.Time { return t0 }, Logger: quiet()})
	f.Poll(context.Background())
	src.set(aircraft.Frame{}, errors.New("boom"))
	f.Poll(context.Background())
	assertDown(t, f.Snapshot())
	if got := f.Snapshot().Decoder.Error; got != "boom" {
		t.Errorf("error = %q", got)
	}
}

func TestSnapshotWireFormat(t *testing.T) {
	now := func() time.Time { return t0.Add(123 * time.Millisecond).In(time.FixedZone("x", 3600)) }
	tests := []struct {
		name string
		loc  *config.Location
		want string
	}{
		{"no location", nil, `{"now":"2026-01-01T12:00:00Z","decoder":{"ok":true,"error":"","state":"unknown"},"aircraft":[]}`},
		{"location", &config.Location{Lat: 10.5, Lon: 20.5},
			`{"now":"2026-01-01T12:00:00Z","decoder":{"ok":true,"error":"","state":"unknown"},"location":{"lat":10.5,"lon":20.5},"aircraft":[]}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// A nil slice from a Source must still encode as an array.
			f := feed.New(&source{frame: aircraft.Frame{Now: t0}}, feed.Options{Clock: now, Location: tt.loc, Logger: quiet()})
			f.Poll(context.Background())
			got, err := json.Marshal(f.Snapshot())
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tt.want {
				t.Errorf("got  %s\nwant %s", got, tt.want)
			}
		})
	}
}

func receive(t *testing.T, ch <-chan feed.Snapshot) feed.Snapshot {
	t.Helper()
	select {
	case s := <-ch:
		return s
	case <-time.After(2 * time.Second):
		t.Fatal("no snapshot")
		return feed.Snapshot{}
	}
}

func TestFanOut(t *testing.T) {
	src := &source{frame: frame(t0, "a1")}
	f := feed.New(src, feed.Options{Clock: func() time.Time { return t0 }, Logger: quiet()})
	f.Poll(context.Background())

	fast, stopFast := f.Subscribe()
	defer stopFast()
	slow, stopSlow := f.Subscribe()
	defer stopSlow()
	gone, stopGone := f.Subscribe()

	for _, ch := range []<-chan feed.Snapshot{fast, gone} {
		if s := receive(t, ch); len(s.Aircraft) != 1 {
			t.Fatalf("latest snapshot not delivered on subscribe: %+v", s)
		}
	}
	stopGone()
	stopGone() // ending twice is harmless

	done := make(chan struct{})
	go func() {
		defer close(done)
		for _, h := range []string{"b1", "c1", "d1"} {
			src.set(frame(t0, h), nil)
			f.Poll(context.Background())
			if got := (<-fast).Aircraft[0].Hex; got != h {
				t.Errorf("fast got %s, want %s", got, h)
			}
		}
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("slow subscriber blocked the feed")
	}
	if got := receive(t, slow).Aircraft[0].Hex; got != "d1" {
		t.Errorf("slow subscriber got %s, want the newest (d1)", got)
	}
	select {
	case s := <-gone:
		t.Errorf("unsubscribed channel received %+v", s)
	default:
	}
}

func TestConcurrentSubscribers(t *testing.T) {
	f := feed.New(&source{frame: frame(t0)}, feed.Options{Clock: func() time.Time { return t0 }, Logger: quiet()})
	var wg sync.WaitGroup
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 50 {
				ch, stop := f.Subscribe()
				f.Poll(context.Background())
				<-ch
				f.Snapshot()
				stop()
			}
		}()
	}
	wg.Wait()
}

func TestRunPollsAndStops(t *testing.T) {
	f := feed.New(&source{frame: frame(t0)}, feed.Options{
		Clock: func() time.Time { return t0 }, Logger: quiet(), Interval: time.Millisecond,
	})
	ch, stop := f.Subscribe()
	defer stop()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); f.Run(ctx) }()
	for range 4 {
		receive(t, ch)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not stop")
	}
}

func TestFileSource(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "aircraft.json")
	src := feed.FileSource{Path: path}
	read := func() (aircraft.Frame, error) { return src.Read(context.Background()) }
	write := func(s string) {
		if err := os.WriteFile(path, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := read(); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("missing: %v", err)
	}
	write(`{"now":1,"aircr`)
	if _, err := read(); err == nil {
		t.Error("half-written: want error")
	}
	write(`{"now":1,"aircraft":[{"hex":"a1"}]}`)
	if f, err := read(); err != nil || len(f.Aircraft) != 1 {
		t.Errorf("valid: %+v %v", f, err)
	}
	write(`{"now":1}` + strings.Repeat(" ", 16<<20))
	if _, err := read(); err == nil {
		t.Error("oversized: want error")
	}
	if _, err := (feed.FileSource{Path: dir}).Read(context.Background()); err == nil {
		t.Error("directory: want error")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := src.Read(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
}
