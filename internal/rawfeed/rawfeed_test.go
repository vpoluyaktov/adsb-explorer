package rawfeed_test

import (
	"context"
	"encoding/json"
	"sync/atomic"
	"testing"
	"time"

	"adsb-explorer/internal/modes/modestest"
	"adsb-explorer/internal/rawfeed"
)

func fake(t *testing.T) *modestest.Server {
	t.Helper()
	s, err := modestest.Listen()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

func run(t *testing.T, opts rawfeed.Options) *rawfeed.Hub {
	t.Helper()
	opts.Tick, opts.Backoff = 5*time.Millisecond, 5*time.Millisecond
	h := rawfeed.New(opts)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); h.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	return h
}

// until reads batches until one satisfies ok.
func until(t *testing.T, batches <-chan []byte, what string, ok func(rawfeed.Batch) bool) rawfeed.Batch {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		select {
		case data := <-batches:
			var b rawfeed.Batch
			if err := json.Unmarshal(data, &b); err != nil {
				t.Fatal(err)
			}
			if ok(b) {
				return b
			}
		case <-deadline:
			t.Fatalf("no batch with %s", what)
		}
	}
}

func inState(state string) func(rawfeed.Batch) bool {
	return func(b rawfeed.Batch) bool { return b.State == state }
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !ok(); time.Sleep(2 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
	}
}

func TestMessagesReachWatchers(t *testing.T) {
	server := fake(t)
	h := run(t, rawfeed.Options{
		Address: server.Address(), Linger: 50 * time.Millisecond,
		Known: func() map[string]bool { return map[string]bool{"abc123": true} },
	})
	time.Sleep(30 * time.Millisecond)
	if server.Clients() != 0 {
		t.Error("connected without a watcher")
	}
	batches, stop, ok := h.Watch()
	if !ok {
		t.Fatal("refused")
	}
	until(t, batches, "ok", inState(rawfeed.StateOK))
	samples := modestest.Samples()
	for _, data := range samples {
		server.Send(modestest.Beast(data, 128))
	}
	var got []rawfeed.Message
	last := until(t, batches, "all messages", func(b rawfeed.Batch) bool {
		got = append(got, b.Messages...)
		return len(got) == len(samples)
	})
	if got[0].N != 1 || got[len(got)-1].N != uint64(len(samples)) || got[0].T == 0 || got[0].RSSI == nil || *got[0].RSSI != -6 {
		t.Errorf("first %+v", got[0])
	}
	total := 0
	for _, n := range last.Counts {
		total += n
	}
	if total != len(samples) || len(last.Counts) != 9 {
		t.Errorf("counts %v", last.Counts)
	}

	// Somebody who joins gets what was last received.
	second, stopSecond, _ := h.Watch()
	until(t, second, "history", func(b rawfeed.Batch) bool { return len(b.Messages) == len(samples) })
	stopSecond()
	stop()
	eventually(t, "disconnection", func() bool { return server.Clients() == 0 })
	third, stopThird, _ := h.Watch()
	defer stopThird()
	if b := until(t, third, "a batch", func(rawfeed.Batch) bool { return true }); len(b.Messages) != 0 {
		t.Error("messages kept after the port was closed")
	}
}

func TestSlowWatcherAndFloodDoNotStallReading(t *testing.T) {
	server := fake(t)
	h := run(t, rawfeed.Options{Address: server.Address()})
	slow, stopSlow, _ := h.Watch()
	defer stopSlow()
	batches, stop, _ := h.Watch()
	defer stop()
	until(t, batches, "ok", inState(rawfeed.StateOK))
	var flood []byte
	for range 3000 {
		flood = append(flood, modestest.Beast(modestest.Samples()[0], 1)...)
	}
	server.Send(flood)
	received, dropped := 0, 0
	until(t, batches, "3000 messages", func(b rawfeed.Batch) bool {
		if len(b.Messages) > 400 {
			t.Errorf("batch of %d", len(b.Messages))
		}
		received, dropped = received+len(b.Messages), dropped+b.Dropped
		return received+dropped == 3000
	})
	if dropped == 0 || len(slow) > cap(slow) {
		t.Errorf("received %d, dropped %d", received, dropped)
	}
}

func TestWatcherLimit(t *testing.T) {
	h := run(t, rawfeed.Options{})
	var stops []func()
	for range rawfeed.MaxWatchers {
		batches, stop, ok := h.Watch()
		if !ok {
			t.Fatal("refused too early")
		}
		until(t, batches, "off", inState(rawfeed.StateOff))
		stops = append(stops, stop)
	}
	if _, _, ok := h.Watch(); ok {
		t.Error("one too many was accepted")
	}
	stops[0]()
	if _, _, ok := h.Watch(); !ok {
		t.Error("a freed place was not given out")
	}
}

func TestReleaseAndErrors(t *testing.T) {
	server := fake(t)
	var released atomic.Bool
	h := run(t, rawfeed.Options{Address: server.Address(), Released: released.Load})
	batches, stop, _ := h.Watch()
	defer stop()
	until(t, batches, "ok", inState(rawfeed.StateOK))
	released.Store(true)
	until(t, batches, "released", inState(rawfeed.StateReleased))
	eventually(t, "disconnection", func() bool { return server.Clients() == 0 })
	released.Store(false)
	until(t, batches, "ok again", inState(rawfeed.StateOK))

	server.Close()
	if b := until(t, batches, "error", inState(rawfeed.StateError)); b.Error == "" {
		t.Error("no error text")
	}
}
