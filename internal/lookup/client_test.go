package lookup_test

// Nothing here reaches the network: requests go to httptest or a fake transport.

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"adsb-explorer/internal/lookup"
)

const (
	aircraftJSON = `{"response":{"aircraft":{"type":"737 MAX 9","icao_type":"B39M","manufacturer":"Boeing",
		"mode_s":"ABC123","registration":"N00000","registered_owner_country_iso_name":"US",
		"registered_owner_country_name":"United States","registered_owner":"Example Air","url_photo":null}}}`
	routeJSON = `{"response":{"flightroute":{"callsign":"ABC123","airline":{"name":"Example Air"},
		"origin":{"iata_code":"AAA","icao_code":"KAAA","name":"Example Intl","municipality":"Exampleville","latitude":1},
		"destination":{"iata_code":"BBB","icao_code":"KBBB","name":"Other Intl","municipality":"Otherton"}}}}`
)

func serve(t *testing.T, h http.HandlerFunc) *lookup.Client {
	t.Helper()
	ts := httptest.NewServer(h)
	t.Cleanup(ts.Close)
	return lookup.NewClient(ts.URL+"/", ts.Client())
}

func reply(status int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}
}

func TestClientDecodesAircraftAndRoute(t *testing.T) {
	var paths []string
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.Method+" "+r.URL.Path)
		if got := r.Header.Get("User-Agent"); got != "flight-map/1.0" {
			t.Errorf("User-Agent = %q", got)
		}
		if strings.Contains(r.URL.Path, "/aircraft/") {
			reply(200, aircraftJSON)(w, r)
			return
		}
		reply(200, routeJSON)(w, r)
	})
	a, err := c.Aircraft(context.Background(), "abc123")
	want := lookup.Aircraft{Registration: "N00000", Type: "737 MAX 9", ICAOType: "B39M",
		Manufacturer: "Boeing", Owner: "Example Air", Country: "United States"}
	if err != nil || a != want {
		t.Errorf("aircraft %+v, %v", a, err)
	}
	r, err := c.Route(context.Background(), "ABC123")
	if err != nil || r.Airline != "Example Air" || r.Origin == nil || r.Destination == nil ||
		*r.Origin != (lookup.Airport{IATA: "AAA", ICAO: "KAAA", Name: "Example Intl", City: "Exampleville"}) ||
		r.Destination.IATA != "BBB" {
		t.Errorf("route %+v, %v", r, err)
	}
	if got := strings.Join(paths, ", "); got != "GET /v0/aircraft/abc123, GET /v0/callsign/ABC123" {
		t.Errorf("requests: %s", got)
	}
}

func TestClientErrors(t *testing.T) {
	tests := []struct {
		name     string
		status   int
		body     string
		notFound bool
	}{
		{"unknown aircraft", 404, `{"response":"unknown aircraft"}`, true},
		{"unknown callsign", 404, `{"response":"unknown callsign"}`, true},
		{"other 404", 404, `{"response":"no such route"}`, false},
		{"404 page", 404, "<html>", false},
		{"server error", 500, "", false},
		{"not JSON", 200, "<html>", false},
		{"truncated", 200, aircraftJSON[:40], false},
		{"no data", 200, `{"response":{}}`, false},
		{"string response", 200, `{"response":"x"}`, false},
		{"oversized", 200, aircraftJSON + strings.Repeat(" ", lookup.MaxResponseSize), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := serve(t, reply(tt.status, tt.body))
			_, aerr := c.Aircraft(context.Background(), "abc123")
			_, rerr := c.Route(context.Background(), "ABC123")
			for _, err := range []error{aerr, rerr} {
				if err == nil || errors.Is(err, lookup.ErrNotFound) != tt.notFound {
					t.Errorf("err = %v", err)
				}
			}
		})
	}
}

func TestClientRateLimited(t *testing.T) {
	for header, want := range map[string]time.Duration{"30": 30 * time.Second, "": 0, "soon": 0, "-5": 0} {
		c := serve(t, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Retry-After", header)
			w.WriteHeader(429)
		})
		_, err := c.Aircraft(context.Background(), "abc123")
		var limited *lookup.RateLimitError
		if !errors.As(err, &limited) || limited.RetryAfter != want {
			t.Errorf("%q: %v", header, err)
		}
	}
}

func TestClientOffline(t *testing.T) {
	ts := httptest.NewServer(http.NotFoundHandler())
	ts.Close()
	if _, err := lookup.NewClient(ts.URL, nil).Aircraft(context.Background(), "abc123"); err == nil {
		t.Error("want error")
	}
}

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestClientDefaultURLAndTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var url string
		c := lookup.NewClient("", &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
			url = r.URL.String()
			<-r.Context().Done()
			return nil, r.Context().Err()
		})})
		start := time.Now()
		_, err := c.Aircraft(context.Background(), "abc123")
		if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) != 5*time.Second {
			t.Errorf("after %v: %v", time.Since(start), err)
		}
		if url != "https://api.adsbdb.com/v0/aircraft/abc123" {
			t.Errorf("url = %s", url)
		}
	})
}
