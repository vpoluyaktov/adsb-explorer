// Package feed polls a decoder source and fans snapshots out to subscribers.
package feed

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"adsb-explorer/internal/aircraft"
	"adsb-explorer/internal/config"
	"adsb-explorer/internal/decoder"
)

const (
	// DefaultInterval is the polling period.
	DefaultInterval = time.Second
	// StaleAfter is the frame age beyond which the decoder is considered down.
	StaleAfter = 10 * time.Second
)

// Source provides decoder frames.
type Source interface {
	Read(ctx context.Context) (aircraft.Frame, error)
}

// DecoderStatus reports whether decoder data is usable.
type DecoderStatus struct {
	OK    bool   `json:"ok"`
	Error string `json:"error"`
	// State is the decoder service state; Error is empty when stopped.
	State decoder.State `json:"state"`
}

// Snapshot is the state sent to clients. It must be treated as read-only.
type Snapshot struct {
	Now      time.Time           `json:"now"`
	Decoder  DecoderStatus       `json:"decoder"`
	Location *config.Location    `json:"location,omitempty"`
	Aircraft []aircraft.Aircraft `json:"aircraft"`
}

// Options configures a Feed. All fields are optional.
type Options struct {
	Clock    func() time.Time
	Location *config.Location
	Logger   *slog.Logger
	Interval time.Duration
	// DecoderState reports the decoder service state; nil means unknown.
	DecoderState func() decoder.State
	// DecoderReason says why the decoder is not running; it replaces the read
	// error when not empty. Optional.
	DecoderReason func() string
}

// Feed keeps the latest snapshot.
type Feed struct {
	src      Source
	clock    func() time.Time
	location *config.Location
	log      *slog.Logger
	interval time.Duration
	state    func() decoder.State
	reason   func() string

	mu     sync.Mutex
	latest Snapshot
	polled bool
	subs   map[chan Snapshot]struct{}
	trails map[string][]Point
	// velocities holds those of the previous good frame, read at velocitiesAt.
	velocities   map[string]velocity
	velocitiesAt time.Time
	// skipping records whether the last good frame had skipped entries.
	skipping bool
}

// New returns a Feed reading from src.
func New(src Source, opts Options) *Feed {
	if opts.Clock == nil {
		opts.Clock = time.Now
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	if opts.Interval <= 0 {
		opts.Interval = DefaultInterval
	}
	if opts.DecoderState == nil {
		opts.DecoderState = func() decoder.State { return decoder.StateUnknown }
	}
	f := &Feed{
		src:      src,
		clock:    opts.Clock,
		location: opts.Location,
		log:      opts.Logger,
		interval: opts.Interval,
		state:    opts.DecoderState,
		reason:   opts.DecoderReason,
		subs:     make(map[chan Snapshot]struct{}),
		trails:   make(map[string][]Point),
	}
	f.latest = f.down(f.clock(), "no data yet")
	return f
}

// Run polls until ctx is cancelled.
func (f *Feed) Run(ctx context.Context) {
	ticker := time.NewTicker(f.interval)
	defer ticker.Stop()
	for {
		f.Poll(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// Poll reads the source once and publishes the resulting snapshot.
func (f *Feed) Poll(ctx context.Context) {
	frame, err := f.src.Read(ctx)
	if ctx.Err() != nil {
		return
	}
	now := f.clock()

	var snap Snapshot
	switch {
	case err != nil:
		snap = f.down(now, err.Error())
	case now.Sub(frame.Now) > StaleAfter:
		snap = f.down(now, "decoder data is stale")
	default:
		snap = f.down(now, "")
		snap.Decoder.OK = true
		if frame.Aircraft != nil {
			snap.Aircraft = frame.Aircraft
		}
		f.noteSkipped(frame.Skipped)
		f.markHeadings(frame.Now, snap.Aircraft)
		f.extendTrails(frame.Now, snap.Aircraft)
	}
	f.pruneTrails(now)
	f.publish(snap)
}

func (f *Feed) noteSkipped(count int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if (count > 0) == f.skipping {
		return
	}
	f.skipping = count > 0
	if f.skipping {
		f.log.Warn("skipping undecodable aircraft entries", "count", count)
	} else {
		f.log.Info("all aircraft entries decoded again")
	}
}

func (f *Feed) down(now time.Time, reason string) Snapshot {
	state := f.state()
	if state == decoder.StateStopped {
		reason = ""
	} else if reason != "" && f.reason != nil {
		if known := f.reason(); known != "" {
			reason = known
		}
	}
	return Snapshot{
		Now:      now.UTC().Truncate(time.Second),
		Decoder:  DecoderStatus{Error: reason, State: state},
		Location: f.location,
		Aircraft: []aircraft.Aircraft{},
	}
}

func (f *Feed) publish(snap Snapshot) {
	f.mu.Lock()
	defer f.mu.Unlock()

	stopped := func(d DecoderStatus) bool { return !d.OK && d.State == decoder.StateStopped }
	if !f.polled || f.latest.Decoder.OK != snap.Decoder.OK || stopped(f.latest.Decoder) != stopped(snap.Decoder) {
		switch {
		case snap.Decoder.OK:
			f.log.Info("decoder data available")
		case stopped(snap.Decoder):
			f.log.Info("decoder stopped")
		default:
			f.log.Warn("decoder data unavailable", "reason", snap.Decoder.Error)
		}
	}
	f.polled = true
	f.latest = snap

	for ch := range f.subs {
		// Replace an unread snapshot so slow subscribers never block.
		select {
		case <-ch:
		default:
		}
		ch <- snap
	}
}

// Snapshot returns the latest snapshot.
func (f *Feed) Snapshot() Snapshot {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.latest
}

// Subscribe returns a channel holding the latest snapshot and then receiving
// each new one, and a function that ends the subscription. The channel is never
// closed.
func (f *Feed) Subscribe() (<-chan Snapshot, func()) {
	ch := make(chan Snapshot, 1)
	f.mu.Lock()
	ch <- f.latest
	f.subs[ch] = struct{}{}
	f.mu.Unlock()
	return ch, func() {
		f.mu.Lock()
		delete(f.subs, ch)
		f.mu.Unlock()
	}
}
