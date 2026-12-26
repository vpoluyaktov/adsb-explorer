package decoder

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"time"
)

const (
	// DefaultExecutable is the decoder that process mode runs.
	DefaultExecutable = "/usr/bin/dump1090-mutability"
	// ReleasedMarker is the file in the data folder that keeps a released
	// dongle released across restarts.
	ReleasedMarker = "decoder-released"

	defaultRestartDelay = 10 * time.Second
	defaultKillAfter    = 5 * time.Second
	defaultReadyAfter   = 3 * time.Second
	listTimeout         = 15 * time.Second

	// BeastAddress is where a decoder run by Process serves what it receives.
	BeastAddress = "127.0.0.1:30005"
)

// networkArgs open the Beast output on this computer only and turn every other
// port off, inputs included; 0 does that.
var networkArgs = []string{
	"--net", "--net-bind-address", "127.0.0.1", "--net-bo-port", "30005",
	"--net-bi-port", "0", "--net-ri-port", "0", "--net-ro-port", "0", "--net-sbs-port", "0", "--net-http-port", "0",
}

// ProcessOptions configures a Process. OutputDir and DataDir are required.
type ProcessOptions struct {
	// Executable is the decoder, DefaultExecutable if empty.
	Executable string
	// OutputDir is where the decoder writes aircraft.json.
	OutputDir string
	// DataDir holds the released marker.
	DataDir string
	// Serial selects the dongle; empty takes the first one.
	Serial string
	// Gain is the tuner gain in dB; empty leaves the decoder's default. The
	// decoder uses the nearest step the tuner has, so 0 is the lowest one.
	Gain   string
	Logger *slog.Logger
	// RestartDelay follows an unexpected exit, 10s by default.
	RestartDelay time.Duration
	// KillAfter is how long a stopping decoder may take, 5s by default.
	KillAfter time.Duration
	// ReadyAfter is how long the decoder must stay up to count as running,
	// 3s by default.
	ReadyAfter time.Duration
}

// Process is a Controller that runs the decoder as a child process.
type Process struct {
	opts ProcessOptions

	// opMu serializes Begin, Start, Stop and Close.
	opMu   sync.Mutex
	cancel context.CancelFunc
	done   chan struct{}
	closed bool

	mu     sync.Mutex
	state  State
	reason string
}

// NewProcess returns a Process. Call Begin to start the decoder.
func NewProcess(opts ProcessOptions) *Process {
	if opts.Executable == "" {
		opts.Executable = DefaultExecutable
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	if opts.RestartDelay <= 0 {
		opts.RestartDelay = defaultRestartDelay
	}
	if opts.KillAfter <= 0 {
		opts.KillAfter = defaultKillAfter
	}
	if opts.ReadyAfter <= 0 {
		opts.ReadyAfter = defaultReadyAfter
	}
	return &Process{opts: opts, state: StateStopped}
}

func (p *Process) marker() string { return filepath.Join(p.opts.DataDir, ReleasedMarker) }

// Begin starts the decoder unless the dongle was released earlier.
func (p *Process) Begin() error {
	p.opMu.Lock()
	defer p.opMu.Unlock()
	_, err := os.Stat(p.marker())
	switch {
	case err == nil:
		p.opts.Logger.Info("decoder stays stopped: the dongle was released")
		return nil
	case !errors.Is(err, fs.ErrNotExist):
		// Unsure whether it was released, so leave the dongle alone.
		return fmt.Errorf("read released marker: %w", err)
	}
	p.launch()
	return nil
}

// State implements Controller.
func (p *Process) State(context.Context) (State, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.state, nil
}

// Reason says why the decoder is not running, if something is known.
func (p *Process) Reason() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.reason
}

func (p *Process) set(state State, reason string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.state, p.reason = state, reason
}

// Start implements Controller.
func (p *Process) Start(context.Context) error {
	p.opMu.Lock()
	defer p.opMu.Unlock()
	if p.closed {
		return errors.New("shutting down")
	}
	if err := os.Remove(p.marker()); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("remove released marker: %w", err)
	}
	p.launch()
	return nil
}

// Stop implements Controller. It returns once the decoder has exited, so the
// dongle is free.
func (p *Process) Stop(context.Context) error {
	p.opMu.Lock()
	defer p.opMu.Unlock()
	err := os.WriteFile(p.marker(), []byte("The dongle was released in the web UI.\n"), 0o600)
	p.halt()
	if err != nil {
		return fmt.Errorf("decoder stopped, but it will start again after a restart: %w", err)
	}
	return nil
}

// Close stops the decoder for shutdown, without marking it as released.
func (p *Process) Close() {
	p.opMu.Lock()
	defer p.opMu.Unlock()
	p.closed = true
	p.halt()
}

// launch requires opMu.
func (p *Process) launch() {
	if p.cancel != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	p.cancel, p.done = cancel, make(chan struct{})
	p.set(StateStarting, "")
	go p.supervise(ctx, p.done)
}

// halt requires opMu.
func (p *Process) halt() {
	if p.cancel == nil {
		return
	}
	p.cancel()
	<-p.done
	p.cancel, p.done = nil, nil
	p.set(StateStopped, "")
}

func (p *Process) supervise(ctx context.Context, done chan<- struct{}) {
	defer close(done)
	// Pdeathsig fires when the starting thread ends, so keep it.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	out := newLineLog(p.opts.Logger)
	for {
		state, err := p.runOnce(ctx, out)
		if ctx.Err() != nil {
			return
		}
		reason := ""
		var missing *deviceError
		if errors.As(err, &missing) {
			reason = missing.Error()
		}
		p.set(state, reason)
		out.exit(err, p.opts.RestartDelay)

		select {
		case <-ctx.Done():
			return
		case <-time.After(p.opts.RestartDelay):
		}
	}
}

// runOnce runs the decoder until it exits and returns the state to report
// until the next attempt.
func (p *Process) runOnce(ctx context.Context, out *lineLog) (State, error) {
	args := []string{"--quiet", "--fix", "--write-json", p.opts.OutputDir, "--write-json-every", "1"}
	args = append(args, networkArgs...)
	index := -1
	if p.opts.Gain != "" {
		args = append(args, "--gain", p.opts.Gain)
	}
	if p.opts.Serial != "" {
		var err error
		if index, err = p.findDevice(ctx); err != nil {
			return StateStarting, err
		}
		args = append(args, "--device-index", fmt.Sprint(index))
	}

	runCtx, abort := context.WithCancelCause(ctx)
	defer abort(nil)
	devices := deviceList{}
	out.watch = func(line string) {
		devices.add(line)
		// The list may have changed since it was read, for example by replugging.
		if used, ok := usedDevice(line); ok && p.opts.Serial != "" && (used != index || devices[used] != p.opts.Serial) {
			abort(&deviceError{fmt.Sprintf("dongle with serial %q moved while starting", p.opts.Serial)})
		}
	}
	cmd := p.command(runCtx, args...)
	cmd.Stdout, cmd.Stderr = out, out
	if err := cmd.Start(); err != nil {
		return StateFailed, fmt.Errorf("start decoder: %w", err)
	}
	exited := make(chan struct{})
	var ready sync.WaitGroup
	ready.Go(func() {
		select {
		case <-exited:
		case <-runCtx.Done():
		case <-time.After(p.opts.ReadyAfter):
			p.set(StateRunning, "")
		}
	})
	err := cmd.Wait()
	close(exited)
	ready.Wait()
	p.set(StateStarting, "")
	out.flush()
	p.removeOutput()

	var cause *deviceError
	if errors.As(context.Cause(runCtx), &cause) {
		return StateStarting, cause
	}
	if err == nil {
		err = errors.New("decoder exited")
	}
	return StateStarting, err
}

// command stops the child with SIGTERM, then SIGKILL, when ctx ends.
func (p *Process) command(ctx context.Context, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, p.opts.Executable, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = p.opts.KillAfter
	return cmd
}

// removeOutput keeps a stopped decoder's last aircraft from being shown.
func (p *Process) removeOutput() {
	err := os.Remove(filepath.Join(p.opts.OutputDir, "aircraft.json"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		p.opts.Logger.Warn("remove old decoder output", "error", err)
	}
}
