package decoder_test

// Every Systemctl here has a fake Run, so no test touches the real service.

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"adsb-explorer/internal/decoder"
)

type exitError int

func (e exitError) Error() string { return "exit status" }
func (e exitError) ExitCode() int { return int(e) }

type runner struct {
	mu    sync.Mutex
	calls [][]string
	out   string
	err   error
}

func (r *runner) run(_ context.Context, name string, args ...string) ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, append([]string{name}, args...))
	return []byte(r.out), r.err
}

func TestCommandArgumentsAreFixed(t *testing.T) {
	r := &runner{out: "active\n"}
	s := decoder.Systemctl{Run: r.run}
	ctx := context.Background()
	if _, err := s.State(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	want := [][]string{
		{"systemctl", "is-active", "adsb-decoder.service"},
		{"systemctl", "--no-ask-password", "start", "adsb-decoder.service"},
		{"systemctl", "--no-ask-password", "stop", "adsb-decoder.service"},
	}
	if !slices.EqualFunc(r.calls, want, slices.Equal) {
		t.Errorf("calls = %q", r.calls)
	}
}

func TestStateMapping(t *testing.T) {
	tests := []struct {
		name, out string
		err       error
		want      decoder.State
		wantErr   bool
	}{
		{"active", "active\n", nil, decoder.StateRunning, false},
		{"reloading", "reloading\n", nil, decoder.StateRunning, false},
		{"deactivating", "deactivating\n", exitError(3), decoder.StateRunning, false},
		{"activating", "activating\n", exitError(3), decoder.StateStarting, false},
		{"inactive", "inactive\n", exitError(3), decoder.StateStopped, false},
		{"failed", "failed\n", exitError(3), decoder.StateFailed, false},
		{"not installed", "inactive\n", exitError(4), decoder.StateUnknown, true},
		{"unrecognised", "maintenance\n", nil, decoder.StateUnknown, true},
		{"empty", "", nil, decoder.StateUnknown, true},
		{"cannot run", "", errors.New("no systemctl"), decoder.StateUnknown, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := decoder.Systemctl{Run: (&runner{out: tt.out, err: tt.err}).run}.State(context.Background())
			if got != tt.want || (err != nil) != tt.wantErr {
				t.Errorf("= %q, %v", got, err)
			}
		})
	}
}

func TestActionFailure(t *testing.T) {
	cause := errors.New("access denied")
	s := decoder.Systemctl{Run: (&runner{err: cause}).run}
	for _, action := range []func(context.Context) error{s.Start, s.Stop} {
		if err := action(context.Background()); !errors.Is(err, cause) {
			t.Errorf("err = %v", err)
		}
	}
}

type controller struct {
	mu       sync.Mutex
	state    decoder.State
	queryErr error
	actErr   error
	actCtx   error
	deadline bool
}

func (c *controller) State(context.Context) (decoder.State, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state, c.queryErr
}

func (c *controller) act(ctx context.Context, result decoder.State) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.actCtx = ctx.Err()
	_, c.deadline = ctx.Deadline()
	if c.actErr == nil {
		c.state = result
	}
	return c.actErr
}

func (c *controller) Start(ctx context.Context) error { return c.act(ctx, decoder.StateRunning) }
func (c *controller) Stop(ctx context.Context) error  { return c.act(ctx, decoder.StateStopped) }

func TestMonitorRefreshAndActions(t *testing.T) {
	c := &controller{state: decoder.StateRunning}
	m := decoder.NewMonitor(c, decoder.Options{Logger: slog.New(slog.DiscardHandler)})
	ctx := context.Background()
	if got := m.State(); got != decoder.StateUnknown {
		t.Errorf("before refresh: %q", got)
	}
	if got := m.Refresh(ctx); got != decoder.StateRunning || m.State() != got {
		t.Errorf("refresh: %q", got)
	}
	if got, err := m.Stop(ctx); err != nil || got != decoder.StateStopped || m.State() != got {
		t.Errorf("stop: %q %v", got, err)
	}
	if got, err := m.Start(ctx); err != nil || got != decoder.StateRunning || m.State() != got {
		t.Errorf("start: %q %v", got, err)
	}

	// A failed action still reports and caches the real state.
	c.actErr, c.state = errors.New("denied"), decoder.StateFailed
	if got, err := m.Start(ctx); err == nil || got != decoder.StateFailed || m.State() != got {
		t.Errorf("failed start: %q %v", got, err)
	}
}

func TestMonitorActionOutlivesTheRequest(t *testing.T) {
	c := &controller{}
	m := decoder.NewMonitor(c, decoder.Options{})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := m.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	if c.actCtx != nil || !c.deadline {
		t.Errorf("action context err=%v deadline=%v", c.actCtx, c.deadline)
	}
}

func TestMonitorQueryErrorIsUnknownAndLoggedOnce(t *testing.T) {
	var logs bytes.Buffer
	c := &controller{state: decoder.StateRunning, queryErr: errors.New("no bus")}
	m := decoder.NewMonitor(c, decoder.Options{Logger: slog.New(slog.NewTextHandler(&logs, nil))})
	for range 3 {
		if got := m.Refresh(context.Background()); got != decoder.StateUnknown {
			t.Errorf("state %q", got)
		}
	}
	if n := strings.Count(logs.String(), "\n"); n != 1 {
		t.Errorf("%d log lines:\n%s", n, &logs)
	}
}

func TestMonitorRun(t *testing.T) {
	c := &controller{state: decoder.StateStopped}
	m := decoder.NewMonitor(c, decoder.Options{Interval: time.Millisecond})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); m.Run(ctx) }()
	await := func(want decoder.State) {
		for start := time.Now(); m.State() != want; time.Sleep(time.Millisecond) {
			if time.Since(start) > 2*time.Second {
				t.Fatalf("state never became %q", want)
			}
		}
	}
	await(decoder.StateStopped)
	c.mu.Lock()
	c.state = decoder.StateRunning
	c.mu.Unlock()
	await(decoder.StateRunning)
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not stop")
	}
}

var (
	_ decoder.Controller = decoder.Systemctl{}
	_ decoder.Controller = (*controller)(nil)
)
