package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"adsb-explorer/internal/history"
)

// serve runs the application, in systemd mode with the fake systemctl, and
// returns its base URL and a function that shuts it down.
func serve(t *testing.T, dir, address string) (string, func()) {
	t.Helper()
	cmd := command(t, dir)
	stderr, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	lines := bufio.NewScanner(stderr)
	var logs strings.Builder
	for lines.Scan() {
		logs.WriteString(lines.Text() + "\n")
		if !strings.Contains(lines.Text(), "listening") {
			continue
		}
		done := make(chan struct{})
		go func() {
			defer close(done)
			if _, err := io.Copy(io.Discard, stderr); err != nil {
				t.Error(err)
			}
		}()
		return "http://" + address, func() {
			if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
				t.Fatal(err)
			}
			<-done
			if err := cmd.Wait(); err != nil {
				t.Errorf("exit: %v", err)
			}
		}
	}
	t.Fatalf("never listened:\n%s", logs.String())
	return "", nil
}

// The running app serves recorded flights to a logged-in user.
func TestFlightSearchIsServed(t *testing.T) {
	dir := t.TempDir()
	address := freeAddress(t)
	input := filepath.Join(dir, "aircraft.json")
	write(t, filepath.Join(dir, "config.json"), `{"listen":"`+address+`","aircraft_json":"`+input+
		`","data_dir":"data","lookups":false,"location":{"lat":10,"lon":20}}`)
	write(t, input, `{"now":`+strconv.FormatInt(time.Now().Unix(), 10)+
		`,"aircraft":[{"hex":"abc123","flight":"TEST123","messages":10,"seen":0,"seen_pos":0,`+
		`"lat":10.6,"lon":20.6,"altitude":3850}]}`)

	var client *http.Client
	var base string
	get := func(path string) (int, string) {
		t.Helper()
		res, err := client.Get(base + path)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatal(err)
		}
		if err := res.Body.Close(); err != nil {
			t.Fatal(err)
		}
		return res.StatusCode, string(body)
	}
	login := func() {
		t.Helper()
		jar, err := cookiejar.New(nil)
		if err != nil {
			t.Fatal(err)
		}
		client = &http.Client{Jar: jar, Timeout: 10 * time.Second}
		for _, path := range []string{"/api/flights", "/api/flights/1"} {
			if code, _ := get(path); code != http.StatusUnauthorized {
				t.Errorf("anonymous %s: %d", path, code)
			}
		}
		password := read(t, filepath.Join(dir, "data", "initial-password.txt"))
		post(t, client, base+"/api/login", `{"username":"admin","password":"`+password+`"}`)
	}

	base, stop := serve(t, dir, address)
	login()
	waitFor(t, "the aircraft", func() bool {
		_, body := get("/api/history")
		return strings.Contains(body, `"aircraft":1`)
	})
	// Shutting down saves the flight; it is still in progress afterwards.
	stop()
	base, stop = serve(t, dir, address)
	defer stop()
	login()

	code, body := get("/api/flights?q=test&from=" + time.Now().Add(-time.Hour).Format(time.DateOnly))
	var page struct {
		Flights []struct {
			ID     int64
			Hex    string
			Flight string
			Points int
		}
		Recording bool
	}
	if err := json.Unmarshal([]byte(body), &page); err != nil || code != http.StatusOK {
		t.Fatalf("search: %d %s %v", code, body, err)
	}
	if len(page.Flights) != 1 || page.Flights[0].Hex != "abc123" || page.Flights[0].Flight != "TEST123" ||
		page.Flights[0].Points != 1 || !page.Recording {
		t.Fatalf("search: %s", body)
	}
	id := strconv.FormatInt(page.Flights[0].ID, 10)
	if code, body := get("/api/flights/" + id); code != http.StatusOK ||
		!strings.Contains(body, `"track":[{"t":`) || !strings.Contains(body, `"lat":10.6,"lon":20.6,"alt":3850}]`) {
		t.Errorf("flight: %d %s", code, body)
	}
	if _, body := get("/api/history"); !strings.Contains(body, `"flight_id":`+id) {
		t.Errorf("history: %s", body)
	}
}

// With an unusable database, live data and login keep working.
func TestLiveDataWithoutDatabase(t *testing.T) {
	dir := t.TempDir()
	address := freeAddress(t)
	input := filepath.Join(dir, "aircraft.json")
	write(t, filepath.Join(dir, "config.json"), `{"listen":"`+address+`","aircraft_json":"`+input+
		`","data_dir":"data","lookups":false}`)
	write(t, input, `{"now":`+strconv.FormatInt(time.Now().Unix(), 10)+
		`,"aircraft":[{"hex":"abc123","messages":10,"seen":0}]}`)
	if err := os.MkdirAll(filepath.Join(dir, "data"), 0o700); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "data", history.FileName), strings.Repeat("not a database ", 100))

	base, stop := serve(t, dir, address)
	defer stop()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Jar: jar, Timeout: 10 * time.Second}
	post(t, client, base+"/api/login",
		`{"username":"admin","password":"`+read(t, filepath.Join(dir, "data", "initial-password.txt"))+`"}`)
	get := func(path string) (int, string) {
		t.Helper()
		res, err := client.Get(base + path)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(res.Body)
		if err := errors.Join(err, res.Body.Close()); err != nil {
			t.Fatal(err)
		}
		return res.StatusCode, string(body)
	}
	waitFor(t, "the aircraft", func() bool {
		_, body := get("/api/snapshot")
		return strings.Contains(body, "abc123")
	})
	for path, want := range map[string][]int{
		"/api/trails": {200}, "/api/me": {200}, "/api/history": {503},
		"/api/flights": {503}, "/api/flights/1": {503},
	} {
		if code, body := get(path); !slices.Contains(want, code) || strings.Contains(body, dir) {
			t.Errorf("%s: %d %s", path, code, body)
		}
	}
}
