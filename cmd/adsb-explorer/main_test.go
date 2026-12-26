package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/cookiejar"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// The test binary doubles as the application when this variable is set.
const runMain = "ADSB_EXPLORER_TEST_RUN_MAIN"

func TestMain(m *testing.M) {
	if os.Getenv(runMain) == "1" {
		// Never the installed decoder: a test without a fake gets none.
		decoderExecutable = os.Getenv(fakeDecoder)
		if decoderExecutable == "" {
			decoderExecutable = "/nonexistent/decoder"
		}
		// Never the real map service either.
		mapService = os.Getenv(fakeMaps)
		if mapService == "" {
			mapService = "http://127.0.0.1:1"
		}
		onlineService = "http://127.0.0.1:1"
		weatherFile = "http://127.0.0.1:1"
		openSkyAuth, openSkyAPI = "http://127.0.0.1:1", "http://127.0.0.1:1"
		main()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func command(t *testing.T, dir string, args ...string) *exec.Cmd {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	cmd := exec.CommandContext(ctx, os.Args[0], args...)
	cmd.Dir = dir
	// PATH holds only a fake systemctl, so the real decoder is out of reach.
	bin := filepath.Join(dir, "fakebin")
	if err := os.MkdirAll(bin, 0o700); err != nil {
		t.Fatal(err)
	}
	fake := "#!/bin/sh\necho \"$*\" >> '" + filepath.Join(dir, "systemctl.log") + "'\necho active\n"
	if err := os.WriteFile(filepath.Join(bin, "systemctl"), []byte(fake), 0o700); err != nil {
		t.Fatal(err)
	}
	cmd.Env = append(os.Environ(), runMain+"=1", "PATH="+bin, "HTTPS_PROXY=http://127.0.0.1:1")
	return cmd
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(b))
}

func TestStartupErrors(t *testing.T) {
	tests := map[string]struct {
		config string
		args   []string
	}{
		"explicit config missing": {"", []string{"-config", "nope.json"}},
		"unknown field":           {`{"nope":1}`, nil},
		"malformed":               {`{`, nil},
		"bad coordinates":         {`{"location":{"lat":91,"lon":0}}`, nil},
		"stray argument":          {"", []string{"extra"}},
		"bad listen":              {`{"listen":"256.0.0.1:x"}`, nil},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			if tt.config != "" {
				write(t, filepath.Join(dir, "config.json"), tt.config)
			}
			out, err := command(t, dir, tt.args...).CombinedOutput()
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != 1 {
				t.Errorf("err = %v, output %s", err, out)
			}
		})
	}
}

// First start, log in, stream over a WebSocket, shut down with it open, reset.
func TestLifecycle(t *testing.T) {
	dir := t.TempDir()
	input := filepath.Join(dir, "aircraft.json")
	now := strconv.FormatInt(time.Now().Add(20*time.Second).Unix(), 10)
	write(t, input, `{"now":`+now+`,"aircraft":[{"hex":"a1","seen":1}]}`)
	write(t, filepath.Join(dir, "config.json"),
		`{"listen":"127.0.0.1:0","aircraft_json":"`+input+`","data_dir":"data","lookups":false}`)

	cmd := command(t, dir)
	stderr, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	var logs strings.Builder
	lines := bufio.NewScanner(stderr)
	address := ""
	listening := regexp.MustCompile(`listening.*address=(\S+)`)
	for address == "" && lines.Scan() {
		logs.WriteString(lines.Text() + "\n")
		if m := listening.FindStringSubmatch(lines.Text()); m != nil {
			address = m[1]
		}
	}
	if address == "" {
		t.Fatalf("never listened:\n%s", logs.String())
	}
	drained := make(chan struct{})
	go func() {
		defer close(drained)
		for lines.Scan() {
			logs.WriteString(lines.Text() + "\n")
		}
	}()

	password := read(t, filepath.Join(dir, "data", "initial-password.txt"))
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Jar: jar, Timeout: 10 * time.Second}
	base := "http://" + address
	res, err := client.Post(base+"/api/login", "application/json",
		strings.NewReader(`{"username":"admin","password":"`+password+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := res.Body.Close(); err != nil || res.StatusCode != 200 {
		t.Fatalf("login %d %v", res.StatusCode, err)
	}

	get := func(path string) string {
		res, err := client.Get(base + path)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(res.Body)
		if err := errors.Join(err, res.Body.Close()); err != nil || res.StatusCode != 200 {
			t.Fatalf("%s: %d %v", path, res.StatusCode, err)
		}
		return string(body)
	}
	const disabled = `{"aircraft":{"status":"disabled"},"route":{"status":"disabled"}}`
	if got := get("/api/lookup/abc123?callsign=TEST123"); got != disabled {
		t.Errorf("lookups false: %s", got)
	}
	// Recording is asynchronous.
	for deadline := time.Now().Add(5 * time.Second); !strings.Contains(get("/api/history"), `"aircraft":1`); {
		if time.Now().After(deadline) {
			t.Fatalf("history not recorded: %s", get("/api/history"))
		}
		time.Sleep(50 * time.Millisecond)
	}
	if info, err := os.Stat(filepath.Join(dir, "data", "history.db")); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("history.db: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, base+"/ws", &websocket.DialOptions{HTTPClient: &http.Client{Jar: jar}})
	if err != nil {
		t.Fatal(err)
	}
	for {
		_, data, err := conn.Read(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var snap struct {
			Decoder struct {
				OK    bool
				State string
			}
			Aircraft []struct{ Hex string }
		}
		if err := json.Unmarshal(data, &snap); err != nil {
			t.Fatal(err)
		}
		if snap.Decoder.OK && len(snap.Aircraft) == 1 {
			if snap.Decoder.State != "running" {
				t.Errorf("decoder state %q", snap.Decoder.State)
			}
			break
		}
	}

	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	for {
		if _, _, err := conn.Read(ctx); err != nil {
			if got := websocket.CloseStatus(err); got != websocket.StatusGoingAway {
				t.Errorf("close status %v (%v)", got, err)
			}
			break
		}
	}
	<-drained
	if err := cmd.Wait(); err != nil {
		t.Errorf("exit: %v\n%s", err, logs.String())
	}
	// Running the app must only ever query the decoder.
	for _, call := range strings.Split(read(t, filepath.Join(dir, "systemctl.log")), "\n") {
		if call != "is-active adsb-decoder.service" {
			t.Errorf("systemctl %s", call)
		}
	}
	if strings.Contains(logs.String(), password) {
		t.Error("password was logged")
	}

	out, err := command(t, dir, "-reset-password").CombinedOutput()
	if err != nil {
		t.Fatalf("reset: %v %s", err, out)
	}
	fresh := read(t, filepath.Join(dir, "data", "initial-password.txt"))
	if fresh == password || len(fresh) != 20 {
		t.Error("password not replaced")
	}
	if strings.Contains(string(out), fresh) || strings.Contains(string(out), "listening") {
		t.Errorf("reset must not log the password or serve: %s", out)
	}
}

// A broken database must not stop live data.
func TestStartsWithUnusableHistory(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "data", "history.db"), 0o700); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "config.json"), `{"listen":"127.0.0.1:0","data_dir":"data","lookups":false}`)
	cmd := command(t, dir)
	stderr, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	var logs strings.Builder
	lines := bufio.NewScanner(stderr)
	for lines.Scan() {
		logs.WriteString(lines.Text() + "\n")
		if m := regexp.MustCompile(`listening.*address=(\S+)`).FindStringSubmatch(lines.Text()); m != nil {
			// Flight search stays behind login without a usable database.
			res, err := http.Get("http://" + m[1] + "/api/flights")
			if err != nil {
				t.Fatal(err)
			}
			if err := res.Body.Close(); err != nil || res.StatusCode != http.StatusUnauthorized {
				t.Errorf("flights without history: %d %v", res.StatusCode, err)
			}
			if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := cmd.Wait(); err != nil {
		t.Errorf("exit: %v", err)
	}
	for _, want := range []string{"history disabled", "listening"} {
		if !strings.Contains(logs.String(), want) {
			t.Errorf("no %q in:\n%s", want, logs.String())
		}
	}
}
