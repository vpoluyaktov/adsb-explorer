package server_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"adsb-explorer/internal/history"
	"adsb-explorer/internal/server"
)

type flights struct {
	err   error
	query *history.Query
}

func (f flights) Search(_ context.Context, q history.Query) (history.Page, error) {
	if f.query != nil {
		*f.query = q
	}
	return history.Page{Flights: []history.Flight{}, Recording: true}, f.err
}

func (f flights) Flight(_ context.Context, id int64) (history.FlightTrack, error) {
	if id != 7 && f.err == nil {
		return history.FlightTrack{}, history.ErrNotFound
	}
	return history.FlightTrack{Flight: history.Flight{ID: id, Hex: "abc123"}}, f.err
}

func TestFlightsAPI(t *testing.T) {
	var query history.Query
	e := newEnv(t, func(o *server.Options) {
		o.Flights, o.TimeZone = flights{query: &query}, time.FixedZone("test", 3600)
	})
	cookie := e.session(t)
	for _, path := range []string{"/api/flights", "/api/flights/7", "/api/flights/8", "/api/flights?limit=0"} {
		if code := e.do("GET", path, "", nil).Code; code != 401 {
			t.Errorf("anonymous %s = %d", path, code)
		}
	}
	w := e.do("GET", "/api/flights?from=2026-01-02&q=ab&limit=10", "", cookie)
	if w.Code != 200 || w.Body.String() != `{"flights":[],"next":"","recording":true}` {
		t.Errorf("%d %s", w.Code, w.Body)
	}
	if query.Search != "ab" || query.Limit != 10 || !query.From.Equal(time.Date(2026, 1, 1, 23, 0, 0, 0, time.UTC)) {
		t.Errorf("query %+v", query)
	}
	if w := e.do("GET", "/api/flights/7", "", cookie); w.Code != 200 {
		t.Errorf("flight: %d %s", w.Code, w.Body)
	}
	for path, want := range map[string]int{
		"/api/flights?limit=201": 400, "/api/flights?sort=x": 400, "/api/flights?from=x": 400,
		"/api/flights?cursor=%21": 400, "/api/flights?emergency=yes": 400,
		"/api/flights/8": 404, "/api/flights/abc": 404, "/api/flights/99999999999999999999": 404,
	} {
		if w := e.do("GET", path, "", cookie); w.Code != want {
			t.Errorf("%s = %d, want %d: %s", path, w.Code, want, w.Body)
		}
	}
	for _, path := range []string{"/api/flights", "/api/flights/7"} {
		for _, method := range []string{"POST", "DELETE", "PUT"} {
			if code := e.do(method, path, "", cookie).Code; code != 405 {
				t.Errorf("%s %s = %d", method, path, code)
			}
		}
	}
}

// Database errors are not shown to clients.
func TestFlightsDatabaseFailure(t *testing.T) {
	e := newEnv(t, func(o *server.Options) { o.Flights = flights{err: errors.New("secret path")} })
	cookie := e.session(t)
	for _, path := range []string{"/api/flights", "/api/flights/7"} {
		if w := e.do("GET", path, "", cookie); w.Code != 503 || w.Body.String() != `{"error":"history unavailable"}` {
			t.Errorf("%s: %d %s", path, w.Code, w.Body)
		}
	}
}

func TestTimeZoneName(t *testing.T) {
	for _, name := range []string{"America/New_York", ""} {
		e := newEnv(t, func(o *server.Options) {
			o.ZoneName, o.Flights, o.History = name, flights{}, historian{}
		})
		cookie := e.session(t)
		for _, path := range []string{"/api/history", "/api/flights"} {
			body := e.do("GET", path, "", cookie).Body.String()
			want := `"time_zone":"` + name + `"`
			if name != "" && !strings.Contains(body, want) || name == "" && strings.Contains(body, "time_zone") {
				t.Errorf("%q %s: %s", name, path, body)
			}
		}
	}
}
