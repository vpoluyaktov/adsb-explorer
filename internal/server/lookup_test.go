package server_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"adsb-explorer/internal/history"
	"adsb-explorer/internal/lookup"
	"adsb-explorer/internal/server"
)

type lookuper struct{ calls []string }

func (l *lookuper) Lookup(_ context.Context, hex, callsign string) lookup.Response {
	l.calls = append(l.calls, hex+"/"+callsign)
	return lookup.Response{
		Aircraft: lookup.AircraftResult{Status: lookup.StatusUnavailable},
		Route:    lookup.RouteResult{Status: lookup.StatusUnknown},
	}
}

type historian struct {
	report history.Report
	err    error
}

func (h historian) Report(context.Context) (history.Report, error) { return h.report, h.err }

func TestLookupAPI(t *testing.T) {
	l := &lookuper{}
	e := newEnv(t, func(o *server.Options) { o.Lookup = l })
	cookie := e.session(t)

	if w := e.do("GET", "/api/lookup/abc123", "", nil); w.Code != 401 || len(l.calls) != 0 {
		t.Errorf("anonymous: %d %v", w.Code, l.calls)
	}
	// An upstream failure is still 200.
	w := e.do("GET", "/api/lookup/abc123?callsign=TEST123", "", cookie)
	if w.Code != 200 || w.Body.String() != `{"aircraft":{"status":"unavailable"},"route":{"status":"unknown"}}` {
		t.Errorf("%d %s", w.Code, w.Body)
	}
	e.do("GET", "/api/lookup/ABC123", "", cookie)
	if want := []string{"abc123/TEST123", "ABC123/"}; !slices.Equal(l.calls, want) {
		t.Errorf("calls %q", l.calls)
	}

	l.calls = nil
	for _, path := range []string{
		"/api/lookup/abc12", "/api/lookup/abc1234", "/api/lookup/~abc12", "/api/lookup/xyz123",
		"/api/lookup/..%2f..%2fx", "/api/lookup/abc123?callsign=a", "/api/lookup/abc123?callsign=abc123",
		"/api/lookup/abc123?callsign=TOOLONG99", "/api/lookup/abc123?callsign=AB%2F..",
	} {
		w := e.do("GET", path, "", cookie)
		if w.Code != 400 || w.Body.String() != `{"error":"invalid request"}` {
			t.Errorf("%s: %d %s", path, w.Code, w.Body)
		}
	}
	if len(l.calls) != 0 {
		t.Errorf("invalid input looked up: %q", l.calls)
	}
	for _, path := range []string{"/api/lookup", "/api/lookup/", "/api/lookup/abc123/x"} {
		if code := e.do("GET", path, "", cookie).Code; code != 404 {
			t.Errorf("%s = %d", path, code)
		}
	}
	if code := e.do("POST", "/api/lookup/abc123", "", cookie).Code; code != 405 {
		t.Errorf("POST = %d", code)
	}
}

func TestLookupNotConfigured(t *testing.T) {
	e := newEnv(t)
	w := e.do("GET", "/api/lookup/abc123", "", e.session(t))
	want := `{"aircraft":{"status":"disabled"},"route":{"status":"disabled"}}`
	if w.Code != 200 || w.Body.String() != want {
		t.Errorf("%d %s, want %s", w.Code, w.Body, want)
	}
}

func TestHistoryAPI(t *testing.T) {
	report := history.Report{Today: history.Day{Day: "2026-01-01"}, Days: []history.Day{}}
	e := newEnv(t, func(o *server.Options) { o.History = historian{report: report} })
	cookie := e.session(t)
	if code := e.do("GET", "/api/history", "", nil).Code; code != 401 {
		t.Errorf("anonymous = %d", code)
	}
	w := e.do("GET", "/api/history", "", cookie)
	if w.Code != 200 || w.Body.String() != `{"farthest":null,"today":{"day":"2026-01-01","aircraft":0},"days":[],"recording":false}` {
		t.Errorf("%d %s", w.Code, w.Body)
	}
	if code := e.do("POST", "/api/history", "", cookie).Code; code != 405 {
		t.Errorf("POST = %d", code)
	}
}

// A database failure must leave live data working and hide details.
func TestHistoryUnavailable(t *testing.T) {
	for name, h := range map[string]server.Historian{
		"failing":        historian{err: errors.New("disk I/O error at /secret/path")},
		"not configured": nil,
	} {
		e := newEnv(t, func(o *server.Options) { o.History = h })
		cookie := e.session(t)
		w := e.do("GET", "/api/history", "", cookie)
		if w.Code != 503 || w.Body.String() != `{"error":"history unavailable"}` {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
		if code := e.do("GET", "/api/snapshot", "", cookie).Code; code != 200 {
			t.Errorf("%s: snapshot = %d", name, code)
		}
	}
}
