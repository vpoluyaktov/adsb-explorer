package airspace_test

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"adsb-explorer/internal/airspace"
	"adsb-explorer/internal/airspace/airspacetest"
)

// Every way a download can break leaves the old file and nothing beside it.
func TestOldFileSurvivesBrokenAnswers(t *testing.T) {
	fake := airspacetest.New()
	var broken atomic.Pointer[http.HandlerFunc]
	// Only pages of the last layer break, after all others succeeded.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if h := broken.Load(); h != nil && strings.HasPrefix(r.URL.Path, "/ATS_Route/") && r.URL.Query().Has("resultOffset") {
			(*h)(w, r)
			return
		}
		fake.ServeHTTP(w, r)
	}))
	defer server.Close()
	dir := t.TempDir()
	fetcher := airspace.Fetcher{BaseURL: server.URL, Backoff: time.Millisecond,
		Client: &http.Client{Timeout: 200 * time.Millisecond}, Logger: slog.New(slog.DiscardHandler)}
	if err := fetcher.Fetch(context.Background(), dir); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(airspace.Path(dir))
	if err != nil {
		t.Fatal(err)
	}
	send := func(body string) func(http.ResponseWriter, *http.Request) {
		return func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(body)) }
	}
	release := make(chan struct{})
	defer close(release)
	for name, answer := range map[string]func(http.ResponseWriter, *http.Request){
		"truncated":       send(`{"features":[{"attributes":{"OBJECTID":1`),
		"error object":    send(`{"error":{"code":500,"message":"no"}}`),
		"not JSON":        send(`<html></html>`),
		"no features":     send(`{"features":[]}`),
		"no OBJECTID":     send(`{"features":[{"attributes":{}},{"attributes":{}}]}`),
		"repeated record": send(`{"features":[{"attributes":{"OBJECTID":1}}]}`),
		"status 503":      func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(503) },
		"cut connection": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Length", "1000")
			_, _ = w.Write([]byte(`{"features":`))
		},
		"timeout": func(http.ResponseWriter, *http.Request) { <-release },
	} {
		handler := http.HandlerFunc(answer)
		broken.Store(&handler)
		if err := fetcher.Fetch(context.Background(), dir); err == nil {
			t.Errorf("%s: want error", name)
		}
		after, err := os.ReadFile(airspace.Path(dir))
		entries, derr := os.ReadDir(dir + "/airspace")
		if err != nil || derr != nil || !bytes.Equal(before, after) || len(entries) != 1 {
			t.Errorf("%s: file changed or left overs: %v %v %v", name, err, derr, entries)
		}
	}

	// Three failures of one request are retried.
	failures := 0
	retried := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if failures++; failures <= 3 {
			w.WriteHeader(500)
			return
		}
		fake.ServeHTTP(w, r)
	})
	broken.Store(&retried)
	if err := fetcher.Fetch(context.Background(), dir); err != nil {
		t.Errorf("retries: %v", err)
	}
}

// A file that was never readable means no map, and the log names no place.
func TestDamagedFirstFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(dir+"/airspace", 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(airspace.Path(dir), []byte("junk"), 0o600); err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	service := airspace.NewService(dir, 10.12345, 20.54321, slog.New(slog.NewTextHandler(&logs, nil)))
	for range 3 {
		if got := service.Response(); got.Gzip != nil {
			t.Error("a map from junk")
		}
	}
	if strings.Count(logs.String(), "\n") != 1 || strings.Contains(logs.String(), "10.12") || strings.Contains(logs.String(), "20.54") {
		t.Errorf("log: %s", logs.String())
	}
}
