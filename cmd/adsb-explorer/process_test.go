package main

import (
	"bufio"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// fakeDecoder names the script that replaces the decoder.
const fakeDecoder = "ADSB_EXPLORER_TEST_DECODER"

type app struct {
	t    *testing.T
	cmd  *exec.Cmd
	logs strings.Builder
	done chan struct{}
}

// startApp runs the application in process mode with a fake decoder that notes
// each of its starts in dir/decoder.pids, and waits until it listens.
func startApp(t *testing.T, dir, address string) *app {
	t.Helper()
	script := filepath.Join(dir, "decoder.sh")
	write(t, script, "#!/bin/sh\necho $$ >> '"+filepath.Join(dir, "decoder.pids")+"'\n"+
		"trap 'exit 0' TERM\n"+
		"echo \"{\\\"now\\\":$(/bin/date +%s),\\\"aircraft\\\":[]}\" > \"$4/aircraft.json\"\n"+
		"while :; do /bin/sleep 0.05; done\n")
	if err := os.Chmod(script, 0o700); err != nil {
		t.Fatal(err)
	}
	a := &app{t: t, cmd: command(t, dir), done: make(chan struct{})}
	a.cmd.Env = append(a.cmd.Env, processEnv(dir, address)...)
	a.cmd.Env = append(a.cmd.Env, fakeDecoder+"="+script)
	write(t, filepath.Join(dir, "config.json"), `{"listen":"`+address+`","lookups":false}`)
	stderr, err := a.cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := a.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	lines := bufio.NewScanner(stderr)
	for lines.Scan() {
		a.logs.WriteString(lines.Text() + "\n")
		if strings.Contains(lines.Text(), "listening") {
			go func() {
				defer close(a.done)
				for lines.Scan() {
					a.logs.WriteString(lines.Text() + "\n")
				}
			}()
			return a
		}
	}
	t.Fatalf("never listened:\n%s", a.logs.String())
	return nil
}

func processEnv(dir, address string) []string {
	return []string{
		"DECODER_MODE=process", "TZ=UTC",
		"APP_DATA_DIR=" + filepath.Join(dir, "data"),
		"AIRCRAFT_JSON=" + filepath.Join(dir, "run", "aircraft.json"),
	}
}

func (a *app) terminate() {
	a.t.Helper()
	if err := a.cmd.Process.Signal(syscall.SIGTERM); err != nil {
		a.t.Fatal(err)
	}
	<-a.done
	if err := a.cmd.Wait(); err != nil {
		a.t.Errorf("exit: %v\n%s", err, a.logs.String())
	}
}

func freeAddress(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := l.Addr().String()
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	return address
}

func decoderPIDs(t *testing.T, dir string) []int {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "decoder.pids"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	var pids []int
	for _, field := range strings.Fields(string(b)) {
		pid, err := strconv.Atoi(field)
		if err != nil {
			t.Fatal(err)
		}
		pids = append(pids, pid)
	}
	return pids
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); !ok(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
	}
}

func gone(pid int) bool { return errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) }

func post(t *testing.T, client *http.Client, url, body string) {
	t.Helper()
	res, err := client.Post(url, "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	_, err = io.Copy(io.Discard, res.Body)
	if err := errors.Join(err, res.Body.Close()); err != nil || res.StatusCode != http.StatusOK {
		t.Fatalf("%s: %d %v", url, res.StatusCode, err)
	}
}

// SIGTERM stops the decoder with the app, and a released dongle stays released.
func TestProcessModeLifecycle(t *testing.T) {
	dir := t.TempDir()
	address := freeAddress(t)
	marker := filepath.Join(dir, "data", "decoder-released")

	a := startApp(t, dir, address)
	waitFor(t, "the decoder", func() bool {
		_, err := os.Stat(filepath.Join(dir, "run", "aircraft.json"))
		return err == nil
	})

	health := command(t, dir, "-healthcheck")
	health.Env = append(health.Env, processEnv(dir, address)...)
	if out, err := health.CombinedOutput(); err != nil {
		t.Errorf("healthcheck: %v %s", err, out)
	}

	a.terminate()
	pids := decoderPIDs(t, dir)
	if len(pids) != 1 || !gone(pids[0]) {
		t.Errorf("decoder outlived the app: %v", pids)
	}
	if _, err := os.Stat(marker); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("shutdown must not release the dongle: %v", err)
	}
	for _, want := range []string{"shutting down", "history flushed"} {
		if !strings.Contains(a.logs.String(), want) {
			t.Errorf("no %q in:\n%s", want, a.logs.String())
		}
	}

	a = startApp(t, dir, address)
	waitFor(t, "the decoder", func() bool { return len(decoderPIDs(t, dir)) == 2 })
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Jar: jar, Timeout: 10 * time.Second}
	password := read(t, filepath.Join(dir, "data", "initial-password.txt"))
	post(t, client, "http://"+address+"/api/login", `{"username":"admin","password":"`+password+`"}`)
	post(t, client, "http://"+address+"/api/decoder", `{"action":"stop"}`)
	if pid := decoderPIDs(t, dir)[1]; !gone(pid) {
		t.Errorf("released, but decoder %d runs", pid)
	}
	a.terminate()

	a = startApp(t, dir, address)
	a.terminate()
	if n := len(decoderPIDs(t, dir)); n != 2 {
		t.Errorf("released dongle was taken again: %d starts", n)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Errorf("released marker: %v", err)
	}
	// Nothing in process mode may reach systemd.
	if _, err := os.Stat(filepath.Join(dir, "systemctl.log")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("systemctl was called: %v", err)
	}
}

func TestHealthcheckFailsWithoutInstance(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "config.json"), `{"listen":"`+freeAddress(t)+`"}`)
	out, err := command(t, dir, "-healthcheck").CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 {
		t.Errorf("err = %v, output %s", err, out)
	}
	if _, err := os.Stat(filepath.Join(dir, "data")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("healthcheck must not create anything: %v", err)
	}
}

func TestDataFolderNotWritable(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root may write anywhere")
	}
	for name, unwritable := range map[string]string{"folder": "data", "database": "data/history.db"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.Mkdir(filepath.Join(dir, "data"), 0o700); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, unwritable)
			if unwritable != "data" {
				write(t, path, "")
			}
			if err := os.Chmod(path, 0o500); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := os.Chmod(path, 0o700); err != nil {
					t.Error(err)
				}
			})
			out, err := command(t, dir).CombinedOutput()
			if err == nil || !strings.Contains(string(out), "sudo chown -R "+strconv.Itoa(os.Getuid())) {
				t.Errorf("err = %v, output %s", err, out)
			}
		})
	}
}

func TestInvalidVariableStopsTheStart(t *testing.T) {
	dir := t.TempDir()
	cmd := command(t, dir)
	cmd.Env = append(cmd.Env, "HISTORY_DAYS=soon")
	out, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "HISTORY_DAYS") {
		t.Errorf("err = %v, output %s", err, out)
	}
}
