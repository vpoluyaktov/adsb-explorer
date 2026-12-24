package rawfeed_test

import (
	"bytes"
	"log/slog"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"adsb-explorer/internal/modes/modestest"
	"adsb-explorer/internal/rawfeed"
)

type buffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *buffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *buffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func TestHeartbeatAndLinger(t *testing.T) {
	server := fake(t)
	h := run(t, rawfeed.Options{Address: server.Address(), Heartbeat: 100 * time.Millisecond, Linger: 200 * time.Millisecond})
	batches, stop, _ := h.Watch()
	until(t, batches, "ok", inState(rawfeed.StateOK))
	start := time.Now()
	for range 3 {
		b := until(t, batches, "an empty batch", func(rawfeed.Batch) bool { return true })
		if b.Messages == nil || len(b.Messages) != 0 {
			t.Errorf("messages %v", b.Messages)
		}
	}
	// Not one per tick, but no longer than the heartbeat apart.
	if took := time.Since(start); took < 150*time.Millisecond || took > 2*time.Second {
		t.Errorf("three heartbeats took %v", took)
	}
	stop()
	left := time.Now()
	time.Sleep(80 * time.Millisecond)
	if server.Clients() != 1 {
		t.Error("closed before the linger time")
	}
	eventually(t, "disconnection", func() bool { return server.Clients() == 0 })
	if time.Since(left) < 200*time.Millisecond {
		t.Error("linger too short")
	}
}

// The decoder stopping and coming back on the same port, with nothing logged of
// the messages.
func TestDecoderRestartAndQuietLog(t *testing.T) {
	server := fake(t)
	address := server.Address()
	var logs buffer
	h := run(t, rawfeed.Options{Address: address, Logger: slog.New(slog.NewTextHandler(&logs,
		&slog.HandlerOptions{Level: slog.LevelDebug}))})
	batches, stop, _ := h.Watch()
	defer stop()
	until(t, batches, "ok", inState(rawfeed.StateOK))
	server.Send(modestest.Beast(modestest.Samples()[0], 9))
	// Garbage and half a frame before the connection ends.
	server.Send([]byte{0xff, 0x1a, '3', 1, 2})
	until(t, batches, "a message", func(b rawfeed.Batch) bool { return len(b.Messages) == 1 })
	server.Close()
	until(t, batches, "error", inState(rawfeed.StateError))
	time.Sleep(60 * time.Millisecond)

	again := listenOn(t, address)
	b := until(t, batches, "ok", inState(rawfeed.StateOK))
	if b.Error != "" {
		t.Errorf("error kept: %q", b.Error)
	}
	eventually(t, "connection", func() bool { return again.Clients() == 1 })
	again.Send(modestest.Beast(modestest.Samples()[1], 9))
	until(t, batches, "the next message", func(b rawfeed.Batch) bool { return len(b.Messages) == 1 && b.Messages[0].N == 2 })

	text := strings.ToLower(logs.String())
	if strings.Contains(text, "abc123") || strings.Contains(text, "8d") && strings.Contains(text, "hex=") {
		t.Errorf("log: %s", text)
	}
	if n := strings.Count(text, "raw data unavailable"); n != 1 {
		t.Errorf("outage logged %d times: %s", n, text)
	}
}

func TestNeverConnectsWhileReleased(t *testing.T) {
	server := fake(t)
	h := run(t, rawfeed.Options{Address: server.Address(), Released: func() bool { return true }})
	batches, stop, _ := h.Watch()
	defer stop()
	until(t, batches, "released", inState(rawfeed.StateReleased))
	time.Sleep(50 * time.Millisecond)
	if server.Clients() != 0 {
		t.Error("connected to a released decoder")
	}
}

// listenOn is a minimal Beast port on a given address.
type port struct {
	mu    sync.Mutex
	conns []net.Conn
}

func listenOn(t *testing.T, address string) *port {
	t.Helper()
	l, err := net.Listen("tcp", address)
	if err != nil {
		t.Skip(err)
	}
	p := &port{}
	t.Cleanup(func() {
		_ = l.Close()
		p.mu.Lock()
		defer p.mu.Unlock()
		for _, c := range p.conns {
			_ = c.Close()
		}
	})
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			p.mu.Lock()
			p.conns = append(p.conns, c)
			p.mu.Unlock()
		}
	}()
	return p
}

func (p *port) Clients() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.conns)
}

func (p *port) Send(data []byte) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, c := range p.conns {
		_, _ = c.Write(data)
	}
}
