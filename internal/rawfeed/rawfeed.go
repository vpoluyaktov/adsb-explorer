// Package rawfeed reads the decoder's Beast port while somebody watches and
// hands out explained messages in batches. The decoder drops a reader that
// falls behind, so the port is read without ever waiting for a watcher.
//
// Messages are only ever held in memory and never logged.
package rawfeed

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"net"
	"slices"
	"sync"
	"time"

	"adsb-explorer/internal/modes"
)

// States of a Batch.
const (
	StateOK         = "ok"
	StateConnecting = "connecting"
	StateReleased   = "released"
	StateOff        = "off"
	StateError      = "error"
)

const (
	// MaxWatchers is how many can watch at once.
	MaxWatchers = 5

	maxBatch    = 400
	recentCount = 200
	countFor    = 60 // seconds
	rateFor     = 5  // seconds
	dialTimeout = 5 * time.Second
	// queued is how many batches a slow watcher may be behind.
	queued = 8
)

// Message is one received message.
type Message struct {
	N uint64 `json:"n"`
	// T is the Unix time of reception in seconds.
	T float64 `json:"t"`
	// RSSI is the signal level in dBFS.
	RSSI *float64 `json:"rssi,omitempty"`
	modes.Message
}

// Batch is what a watcher receives.
type Batch struct {
	State     string  `json:"state"`
	Error     string  `json:"error,omitempty"`
	PerSecond float64 `json:"per_second"`
	// Dropped counts the messages left out of this batch.
	Dropped  int            `json:"dropped"`
	Counts   map[string]int `json:"counts"`
	Messages []Message      `json:"messages"`
}

// Options configures a Hub. All fields are optional.
type Options struct {
	// Address is the Beast port, host:port; empty means raw data is not set up.
	Address string
	// Receiver resolves aircraft positions.
	Receiver *modes.Position
	// Released reports that the dongle was released, so nothing will come.
	Released func() bool
	// Known returns the addresses of the aircraft currently received.
	Known  func() map[string]bool
	Logger *slog.Logger
	// Tick is the time between batches, 250ms by default.
	Tick time.Duration
	// Heartbeat is the longest time without a batch, 5s by default.
	Heartbeat time.Duration
	// Linger is how long the port stays open after the last watcher left, 60s
	// by default.
	Linger time.Duration
	// Backoff is the wait after a failed connection, doubled up to ten times
	// as long; 1s by default.
	Backoff time.Duration
}

type raw struct {
	at     time.Time
	data   []byte
	signal byte
}

type bucket struct {
	second int64
	counts map[string]int
}

// Hub shares one connection among the watchers.
type Hub struct {
	opts Options

	mu       sync.Mutex
	watchers map[chan []byte]struct{}
	left     time.Time // when the last watcher left
	pending  []raw
	dropped  int
	buckets  [countFor]bucket
	recent   []Message

	// The connection; cancel is nil without one.
	cancel    context.CancelFunc
	connected time.Time // zero until connected
	failed    bool
	retry     time.Time
	wait      time.Duration
	readers   sync.WaitGroup

	// Touched by the Run goroutine only.
	n         uint64
	sent      time.Time
	sentState string
}

// New returns a Hub. It does nothing until Run is called.
func New(opts Options) *Hub {
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	for target, fallback := range map[*time.Duration]time.Duration{
		&opts.Tick: 250 * time.Millisecond, &opts.Heartbeat: 5 * time.Second,
		&opts.Linger: time.Minute, &opts.Backoff: time.Second,
	} {
		if *target <= 0 {
			*target = fallback
		}
	}
	return &Hub{opts: opts, watchers: make(map[chan []byte]struct{})}
}

// Watch returns a channel of encoded batches, the first with the last messages,
// and a function that ends it. ok is false when too many are watching.
func (h *Hub) Watch() (batches <-chan []byte, stop func(), ok bool) {
	released := h.released()
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.watchers) >= MaxWatchers {
		return nil, nil, false
	}
	ch := make(chan []byte, queued)
	now := time.Now()
	batch := h.batch(now, released)
	batch.Messages = append(batch.Messages, h.recent...)
	if data := h.encode(batch); data != nil {
		ch <- data
	}
	h.watchers[ch] = struct{}{}
	return ch, func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		delete(h.watchers, ch)
		if len(h.watchers) == 0 {
			h.left = time.Now()
		}
	}, true
}

// Run manages the connection and sends the batches until ctx is cancelled.
func (h *Hub) Run(ctx context.Context) {
	ticker := time.NewTicker(h.opts.Tick)
	defer ticker.Stop()
	defer func() {
		h.mu.Lock()
		h.disconnect()
		h.mu.Unlock()
		h.readers.Wait()
	}()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			h.tick(ctx, now)
		}
	}
}

func (h *Hub) released() bool { return h.opts.Released != nil && h.opts.Released() }

func (h *Hub) tick(ctx context.Context, now time.Time) {
	released := h.released()

	h.mu.Lock()
	wanted := len(h.watchers) > 0 || !h.left.IsZero() && now.Sub(h.left) < h.opts.Linger
	switch {
	case !wanted:
		h.disconnect()
		// Nothing of it is of use to somebody who comes later.
		h.recent, h.pending, h.dropped, h.buckets = nil, nil, 0, [countFor]bucket{}
		h.failed, h.retry, h.wait = false, time.Time{}, 0
	case released:
		h.disconnect()
		h.failed, h.retry, h.wait = false, time.Time{}, 0
	case h.cancel == nil && h.opts.Address != "" && !now.Before(h.retry):
		readCtx, cancel := context.WithCancel(ctx)
		h.cancel = cancel
		h.readers.Go(func() { h.read(readCtx, cancel) })
	}
	pending, dropped := h.pending, h.dropped
	h.pending, h.dropped = nil, 0
	h.mu.Unlock()

	// Explaining takes time, so the reader is not kept waiting for it.
	messages := h.explain(pending)

	h.mu.Lock()
	defer h.mu.Unlock()
	h.recent = append(h.recent, messages...)
	if extra := len(h.recent) - recentCount; extra > 0 {
		h.recent = slices.Delete(h.recent, 0, extra)
	}
	if len(h.watchers) == 0 {
		return
	}
	batch := h.batch(now, released)
	batch.Messages, batch.Dropped = append(batch.Messages, messages...), dropped
	if len(messages) == 0 && batch.State == h.sentState && now.Sub(h.sent) < h.opts.Heartbeat {
		return
	}
	data := h.encode(batch)
	if data == nil {
		return
	}
	h.sent, h.sentState = now, batch.State
	for ch := range h.watchers {
		// A watcher that is behind loses this batch.
		select {
		case ch <- data:
		default:
		}
	}
}

func (h *Hub) explain(pending []raw) []Message {
	if len(pending) == 0 {
		return nil
	}
	var known map[string]bool
	if h.opts.Known != nil {
		known = h.opts.Known()
	}
	ctx := modes.Context{Receiver: h.opts.Receiver, Known: func(icao string) bool { return known[icao] }}
	out := make([]Message, len(pending))
	for i, r := range pending {
		h.n++
		out[i] = Message{
			N: h.n, T: float64(r.at.UnixMilli()) / 1000, RSSI: modes.SignalDBFS(r.signal),
			Message: modes.Decode(r.data, ctx),
		}
	}
	return out
}

// batch describes the present without messages. It requires h.mu.
func (h *Hub) batch(now time.Time, released bool) Batch {
	b := Batch{State: StateConnecting, Counts: make(map[string]int, len(modes.Kinds)), Messages: []Message{}}
	switch {
	case h.opts.Address == "":
		b.State = StateOff
	case released:
		b.State = StateReleased
	case !h.connected.IsZero():
		b.State = StateOK
	case h.failed:
		b.State, b.Error = StateError, "cannot reach the decoder"
	}
	for _, kind := range modes.Kinds {
		b.Counts[kind] = 0
	}
	second, rate := now.Unix(), 0
	for _, c := range h.buckets {
		age := second - c.second
		if age < 0 || age >= countFor {
			continue
		}
		for kind, n := range c.counts {
			b.Counts[kind] += n
			// Whole seconds only; the present one is still filling.
			if age >= 1 && age <= rateFor {
				rate += n
			}
		}
	}
	if !h.connected.IsZero() {
		over := min(max(second-h.connected.Unix(), 1), rateFor)
		b.PerSecond = math.Round(float64(rate)/float64(over)*10) / 10
	}
	return b
}

func (h *Hub) encode(b Batch) []byte {
	data, err := json.Marshal(b)
	if err != nil {
		h.opts.Logger.Error("encode raw messages", "error", err)
		return nil
	}
	return data
}

// disconnect requires h.mu.
func (h *Hub) disconnect() {
	if h.cancel != nil {
		h.cancel()
		h.cancel, h.connected = nil, time.Time{}
	}
}

// read holds one connection until it fails or is cancelled.
func (h *Hub) read(ctx context.Context, cancel context.CancelFunc) {
	defer cancel()
	err := h.receive(ctx)

	h.mu.Lock()
	defer h.mu.Unlock()
	// Cancelled means disconnect already saw to the state, and another
	// connection may be open by now.
	if ctx.Err() != nil {
		return
	}
	if !h.failed {
		h.opts.Logger.Info("raw data unavailable", "error", err)
	}
	h.cancel, h.connected, h.failed = nil, time.Time{}, true
	h.wait = min(max(2*h.wait, h.opts.Backoff), 10*h.opts.Backoff)
	h.retry = time.Now().Add(h.wait)
}

func (h *Hub) receive(ctx context.Context) error {
	dialer := net.Dialer{Timeout: dialTimeout}
	conn, err := dialer.DialContext(ctx, "tcp", h.opts.Address)
	if err != nil {
		return err
	}
	// Closing is what ends a blocked read.
	stop := context.AfterFunc(ctx, func() {
		if err := conn.Close(); err != nil {
			h.opts.Logger.Debug("close raw data", "error", err)
		}
	})
	defer func() {
		if stop() {
			if err := conn.Close(); err != nil {
				h.opts.Logger.Debug("close raw data", "error", err)
			}
		}
	}()
	h.mu.Lock()
	if ctx.Err() == nil {
		h.connected, h.failed = time.Now(), false
	}
	h.mu.Unlock()

	frames := modes.NewReader(conn)
	for {
		frame, err := frames.Next()
		if err != nil {
			return err
		}
		if !h.add(ctx, frame, time.Now()) {
			return errors.New("closed")
		}
	}
}

// add counts a message and keeps it for the next batch if there is room.
func (h *Hub) add(ctx context.Context, frame modes.Frame, now time.Time) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if ctx.Err() != nil {
		return false
	}
	h.wait = 0
	second := now.Unix()
	c := &h.buckets[second%countFor]
	if c.second != second || c.counts == nil {
		c.second, c.counts = second, make(map[string]int)
	}
	c.counts[modes.Kind(frame.Data)]++
	if len(h.pending) < maxBatch {
		h.pending = append(h.pending, raw{at: now, data: frame.Data, signal: frame.Signal})
	} else {
		h.dropped++
	}
	return true
}
