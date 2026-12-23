// Package decoder starts, stops and monitors the decoder service, which owns
// the SDR dongle.
package decoder

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// Unit is the only service this package controls.
const Unit = "adsb-decoder.service"

// State describes the decoder service.
type State string

// Decoder service states.
const (
	StateRunning  State = "running"
	StateStopped  State = "stopped"
	StateStarting State = "starting"
	StateFailed   State = "failed"
	StateUnknown  State = "unknown"
)

// Controller queries and controls the decoder service.
type Controller interface {
	State(ctx context.Context) (State, error)
	Start(ctx context.Context) error
	Stop(ctx context.Context) error
}

// Runner runs a command without a shell and returns its standard output.
type Runner func(ctx context.Context, name string, args ...string) ([]byte, error)

// Systemctl is a Controller backed by systemctl.
type Systemctl struct {
	// Run executes commands; nil means os/exec.
	Run Runner
}

// exitNoSuchUnit is the is-active status for a unit that is not installed.
const exitNoSuchUnit = 4

func (s Systemctl) run(ctx context.Context, args ...string) ([]byte, error) {
	if s.Run != nil {
		return s.Run(ctx, "systemctl", args...)
	}
	cmd := exec.CommandContext(ctx, "systemctl", args...)
	cmd.WaitDelay = time.Second
	return cmd.Output()
}

// State implements Controller.
func (s Systemctl) State(ctx context.Context) (State, error) {
	// is-active exits non-zero for every state but active, so the printed
	// state decides and the error matters only without a recognised one.
	out, err := s.run(ctx, "is-active", Unit)
	var exit interface{ ExitCode() int }
	if errors.As(err, &exit) && exit.ExitCode() == exitNoSuchUnit {
		return StateUnknown, fmt.Errorf("%s is not installed", Unit)
	}
	switch printed := strings.TrimSpace(string(out)); printed {
	case "active", "reloading", "deactivating": // still holding the dongle
		return StateRunning, nil
	case "activating":
		return StateStarting, nil
	case "inactive":
		return StateStopped, nil
	case "failed":
		return StateFailed, nil
	default:
		if err == nil {
			err = fmt.Errorf("unexpected state %q", printed)
		}
		return StateUnknown, fmt.Errorf("query %s: %w", Unit, err)
	}
}

// Start implements Controller.
func (s Systemctl) Start(ctx context.Context) error { return s.action(ctx, "start") }

// Stop implements Controller.
func (s Systemctl) Stop(ctx context.Context) error { return s.action(ctx, "stop") }

func (s Systemctl) action(ctx context.Context, verb string) error {
	if _, err := s.run(ctx, "--no-ask-password", verb, Unit); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			err = fmt.Errorf("%w: %s", err, strings.TrimSpace(string(exit.Stderr)))
		}
		return fmt.Errorf("systemctl %s %s: %w", verb, Unit, err)
	}
	return nil
}
