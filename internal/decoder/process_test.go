package decoder_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"adsb-explorer/internal/decoder"
)

// The fake lists two dongles for "--device-index ?" and otherwise runs until
// stopped, noting its arguments and process id.
func newProcess(t *testing.T, serial, onTerm string, gain ...string) (*decoder.Process, string) {
	t.Helper()
	dir := t.TempDir()
	script := filepath.Join(dir, "decoder.sh")
	body := `#!/bin/sh
dir='` + dir + `'
case "$*" in
*"--device-index ?"*)
	echo "0: Generic, RTL2832U, SN: AAA"
	echo "1: Generic, RTL2832U, SN: BBB"
	exit 1;;
esac
trap '` + onTerm + `' TERM
echo "$*" > "$dir/args"
echo $$ > "$dir/pid"
while :; do sleep 0.05; done
`
	if err := os.WriteFile(script, []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}
	p := decoder.NewProcess(decoder.ProcessOptions{
		Executable: script, OutputDir: dir, DataDir: dir, Serial: serial, Gain: strings.Join(gain, ""),
		RestartDelay: 50 * time.Millisecond, KillAfter: 500 * time.Millisecond, ReadyAfter: 50 * time.Millisecond,
	})
	t.Cleanup(p.Close)
	return p, dir
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); !ok(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
	}
}

func pid(t *testing.T, dir string) int {
	t.Helper()
	var n int
	eventually(t, "the decoder to start", func() bool {
		b, err := os.ReadFile(filepath.Join(dir, "pid"))
		if err != nil {
			return false
		}
		n, err = strconv.Atoi(strings.TrimSpace(string(b)))
		return err == nil
	})
	return n
}

func alive(pid int) bool { return !errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) }

func state(t *testing.T, p *decoder.Process) decoder.State {
	t.Helper()
	s, err := p.State(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestProcessStopAndStart(t *testing.T) {
	ctx := context.Background()
	p, dir := newProcess(t, "", "exit 0")
	marker := filepath.Join(dir, decoder.ReleasedMarker)
	if err := p.Begin(); err != nil {
		t.Fatal(err)
	}
	first := pid(t, dir)
	eventually(t, "running", func() bool { return state(t, p) == decoder.StateRunning })

	if err := p.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	if alive(first) || state(t, p) != decoder.StateStopped {
		t.Errorf("after stop: alive %t, %s", alive(first), state(t, p))
	}
	if _, err := os.Stat(marker); err != nil {
		t.Errorf("released marker: %v", err)
	}
	if err := p.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(marker); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("marker after start: %v", err)
	}
}

func TestProcessRestartsAfterExit(t *testing.T) {
	p, dir := newProcess(t, "", "exit 0")
	if err := p.Begin(); err != nil {
		t.Fatal(err)
	}
	first := pid(t, dir)
	if err := syscall.Kill(first, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	eventually(t, "a restart", func() bool { return pid(t, dir) != first })
}

func TestProcessCloseKillsAStubbornDecoder(t *testing.T) {
	p, dir := newProcess(t, "", "")
	if err := p.Begin(); err != nil {
		t.Fatal(err)
	}
	child := pid(t, dir)
	p.Close()
	if alive(child) {
		t.Error("decoder outlived Close")
	}
	if err := p.Start(context.Background()); err == nil {
		t.Error("start after close: want error")
	}
	if _, err := os.Stat(filepath.Join(dir, decoder.ReleasedMarker)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("close must not release: %v", err)
	}
}

func TestProcessSelectsDongleBySerial(t *testing.T) {
	p, dir := newProcess(t, "BBB", "exit 0")
	if err := p.Begin(); err != nil {
		t.Fatal(err)
	}
	pid(t, dir)
	args, err := os.ReadFile(filepath.Join(dir, "args"))
	if err != nil || !strings.HasSuffix(strings.TrimSpace(string(args)), "--device-index 1") {
		t.Errorf("args %q, %v", args, err)
	}
}

func TestProcessGain(t *testing.T) {
	for _, tt := range []struct{ serial, gain, want string }{
		{"", "", ""}, {"", "0", "--gain 0"}, {"BBB", "40.2", "--gain 40.2 --device-index 1"},
	} {
		p, dir := newProcess(t, tt.serial, "exit 0", tt.gain)
		if err := p.Begin(); err != nil {
			t.Fatal(err)
		}
		pid(t, dir)
		args, err := os.ReadFile(filepath.Join(dir, "args"))
		got := strings.TrimSpace(string(args))
		if err != nil || !strings.HasSuffix(got, tt.want) || strings.Contains(got, "--gain") != (tt.gain != "") {
			t.Errorf("gain %q: args %q, %v", tt.gain, got, err)
		}
		p.Close()
	}
}

func TestProcessNeverFallsBackToAnotherDongle(t *testing.T) {
	p, dir := newProcess(t, "BB", "exit 0")
	if err := p.Begin(); err != nil {
		t.Fatal(err)
	}
	eventually(t, "a reason", func() bool { return strings.Contains(p.Reason(), `"BB" not found`) })
	if _, err := os.Stat(filepath.Join(dir, "pid")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a decoder was started: %v", err)
	}
}

// The decoder serves Beast output to this computer only; every other port is off.
func TestProcessNetworkArguments(t *testing.T) {
	p, dir := newProcess(t, "", "exit 0")
	if err := p.Begin(); err != nil {
		t.Fatal(err)
	}
	var args string
	eventually(t, "the arguments", func() bool {
		b, err := os.ReadFile(filepath.Join(dir, "args"))
		args = strings.TrimSpace(string(b))
		return err == nil && args != ""
	})
	for _, want := range []string{
		"--net-bind-address 127.0.0.1", "--net-bo-port 30005", "--net-bi-port 0", "--net-ri-port 0",
		"--net-ro-port 0", "--net-sbs-port 0", "--net-http-port 0",
	} {
		if !strings.Contains(args+" ", " "+want+" ") {
			t.Errorf("%q not in %q", want, args)
		}
	}
	if decoder.BeastAddress != "127.0.0.1:30005" || strings.Count(args, "--net-bind-address") != 1 {
		t.Errorf("%s: %q", decoder.BeastAddress, args)
	}
}
