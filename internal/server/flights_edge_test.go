package server_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"adsb-explorer/internal/history"
	"adsb-explorer/internal/server"
)

// A real store that stopped working reveals neither paths nor SQL.
func TestFlightsWithBrokenStore(t *testing.T) {
	store, err := history.Open(context.Background(), filepath.Join(t.TempDir(), history.FileName), history.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	e := newEnv(t, func(o *server.Options) { o.Flights = store })
	cookie := e.session(t)
	for _, path := range []string{"/api/flights", "/api/flights?from=2026-01-01&q=a", "/api/flights/1"} {
		if w := e.do("GET", path, "", cookie); w.Code != 503 || w.Body.String() != `{"error":"history unavailable"}` {
			t.Errorf("%s: %d %s", path, w.Code, w.Body)
		}
	}
	if w := e.do("GET", "/api/snapshot", "", cookie); w.Code != 200 {
		t.Errorf("snapshot: %d", w.Code)
	}
}

// A parameter that cannot be decoded must not be dropped, which would widen the
// search without telling.
func TestMalformedQueryStringIsRejected(t *testing.T) {
	e := newEnv(t, func(o *server.Options) { o.Flights = flights{} })
	cookie := e.session(t)
	for _, query := range []string{"min_alt=%zz", "emergency=1;sort=time", "q=100%"} {
		w := e.do("GET", "/api/flights?"+query, "", cookie)
		if w.Code != 400 || strings.Contains(w.Body.String(), "flights\":") {
			t.Errorf("%s: %d %s", query, w.Code, w.Body)
		}
	}
}
