package decoder

import (
	"context"
	"log/slog"
	"sync"
	"time"
)

const (
	// DefaultRefresh is how often the cached state is updated.
	DefaultRefresh = 3 * time.Second

	queryTimeout  = 5 * time.Second
	actionTimeout = 20 * time.Second
)

// Options configures a Monitor. All fields are optional.
type Options struct {
	Logger   *slog.Logger
	Interval time.Duration
}

// Monitor caches the decoder state and performs actions.
type Monitor struct {
	ctl      Controller
	log      *slog.Logger
	interval time.Duration

	// refreshMu orders queries so an older result cannot replace a newer one.
	refreshMu sync.Mutex
	queryOK   bool

	mu    sync.Mutex
	state State
}

// NewMonitor returns a Monitor in StateUnknown until the first Refresh.
func NewMonitor(ctl Controller, opts Options) *Monitor {
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	if opts.Interval <= 0 {
		opts.Interval = DefaultRefresh
	}
	return &Monitor{ctl: ctl, log: opts.Logger, interval: opts.Interval, queryOK: true, state: StateUnknown}
}

// State returns the cached state.
func (m *Monitor) State() State {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.state
}

// Refresh queries the controller and returns the new state.
func (m *Monitor) Refresh(ctx context.Context) State {
	m.refreshMu.Lock()
	defer m.refreshMu.Unlock()

	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	state, err := m.ctl.State(ctx)
	if err != nil {
		state = StateUnknown
		if m.queryOK {
			m.log.Warn("decoder state unavailable", "error", err)
		}
	}
	m.queryOK = err == nil

	m.mu.Lock()
	defer m.mu.Unlock()
	m.state = state
	return state
}

// Run refreshes the state until ctx is cancelled.
func (m *Monitor) Run(ctx context.Context) {
	ticker := time.NewTicker(m.interval)
	defer ticker.Stop()
	for {
		m.Refresh(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// Start starts the decoder and returns the resulting state.
func (m *Monitor) Start(ctx context.Context) (State, error) { return m.act(ctx, m.ctl.Start) }

// Stop stops the decoder and returns the resulting state.
func (m *Monitor) Stop(ctx context.Context) (State, error) { return m.act(ctx, m.ctl.Stop) }

func (m *Monitor) act(ctx context.Context, action func(context.Context) error) (State, error) {
	// A client disconnecting must not interrupt a half-done action.
	ctx = context.WithoutCancel(ctx)
	actionCtx, cancel := context.WithTimeout(ctx, actionTimeout)
	defer cancel()
	err := action(actionCtx)
	return m.Refresh(ctx), err
}
