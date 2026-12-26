package online

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const (
	clientID     = "test-client"
	clientSecret = "test-secret"
)

// sky is a local stand-in for both OpenSky hosts.
type sky struct {
	*httptest.Server
	mu          sync.Mutex
	tokens      int
	requests    int
	tokenStatus int
	statuses    []int // of the next data requests, then 200
	headers     map[string]string
	body        string
	expiresIn   string
}

func newSky(t *testing.T) *sky {
	t.Helper()
	k := &sky{body: `{"time":1000,"states":null}`, expiresIn: `,"expires_in":1800`, headers: map[string]string{}}
	k.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		k.mu.Lock()
		defer k.mu.Unlock()
		if r.Header.Get("User-Agent") != "flight-map/1.0" {
			t.Errorf("User-Agent %q", r.Header.Get("User-Agent"))
		}
		if r.URL.Path == tokenPath {
			if r.Method != http.MethodPost || r.PostFormValue("grant_type") != "client_credentials" ||
				r.PostFormValue("client_id") != clientID || r.PostFormValue("client_secret") != clientSecret || r.URL.RawQuery != "" {
				t.Errorf("token request %s %s", r.Method, r.URL)
			}
			if k.tokenStatus != 0 {
				w.WriteHeader(k.tokenStatus)
				return
			}
			k.tokens++
			write(t, w, `{"access_token":"token`+strconv.Itoa(k.tokens)+`"`+k.expiresIn+`}`)
			return
		}
		k.requests++
		if r.URL.Path != "/api/states/all" || r.Header.Get("Authorization") != "Bearer token"+strconv.Itoa(k.tokens) {
			t.Errorf("data request %s %q", r.URL.Path, r.Header.Get("Authorization"))
		}
		for name, value := range k.headers {
			w.Header().Set(name, value)
		}
		if len(k.statuses) > 0 {
			status := k.statuses[0]
			k.statuses = k.statuses[1:]
			w.WriteHeader(status)
			return
		}
		write(t, w, k.body)
	}))
	t.Cleanup(k.Close)
	return k
}

func write(t *testing.T, w io.Writer, s string) {
	if _, err := io.WriteString(w, s); err != nil {
		t.Error(err)
	}
}

func (k *sky) set(change func()) {
	k.mu.Lock()
	defer k.mu.Unlock()
	change()
}

func (k *sky) source(c *clock) *OpenSky {
	box, _ := OpenSkyBox(10, 20, 100)
	return NewOpenSky(OpenSkyOptions{AuthURL: k.URL, APIURL: k.URL, ClientID: clientID, ClientSecret: clientSecret, Box: box, Clock: c.Now})
}

func ask(t *testing.T, o *OpenSky) []Aircraft {
	t.Helper()
	list, err := o.Aircraft(context.Background(), 0, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	return list
}

// row builds a state vector. position is its age in seconds, negative for none.
func row(hex string, position, altitude float64, onGround bool) string {
	cells := []any{hex, "TEST1   ", "Nowhere", 1000 - position, 999.0, 20.5, 10.5, altitude, onGround,
		100.0, 89.6, -5.0, nil, 1234.0, "1200", false, 0}
	if position < 0 {
		cells[3], cells[5], cells[6] = nil, nil, nil
	}
	data, err := json.Marshal(cells)
	if err != nil {
		panic(err)
	}
	return string(data)
}

func states(rows ...string) string { return `{"time":1000,"states":[` + strings.Join(rows, ",") + `]}` }

func TestOpenSkyBox(t *testing.T) {
	t.Parallel()
	first, ok := OpenSkyBox(47.5, 20, 100)
	if !ok || first.Cost() != 1 {
		t.Fatalf("%+v costs %d", first, first.Cost())
	}
	for dlat := -0.24; dlat <= 0.24; dlat += 0.04 {
		for dlon := -0.24; dlon <= 0.24; dlon += 0.04 {
			lat, lon := 47.5+dlat, 20+dlon
			box, ok := OpenSkyBox(lat, lon, 100)
			if !ok || box != first {
				t.Fatalf("%v %v: %+v, not %+v", lat, lon, box, first)
			}
			// 100 nm to each side lies inside.
			north := 100 / earthRadiusNM * 180 / math.Pi
			east := north / math.Cos(lat*math.Pi/180)
			if lat-north < box.LatMin || lat+north > box.LatMax || lon-east < box.LonMin || lon+east > box.LonMax {
				t.Fatalf("%v %v is not covered by %+v", lat, lon, box)
			}
		}
	}
	for _, v := range []float64{first.LatMin, first.LonMin, first.LatMax, first.LonMax} {
		if math.Abs(v*100-math.Round(v*100)) > 1e-6 {
			t.Errorf("%v has more than 2 decimals", v)
		}
	}
	for _, lat := range []float64{47, 48} {
		if box, _ := OpenSkyBox(lat, 20, 100); box.Cost() != 1 {
			t.Errorf("latitude %v costs %d", lat, box.Cost())
		}
	}
	for side, cost := range map[float64]int{5: 1, 5.1: 2, 10: 2, 10.1: 3, 20: 3, 20.1: 4} {
		if got := (Box{LatMax: side, LonMax: side}).Cost(); got != cost {
			t.Errorf("side %v costs %d", side, got)
		}
	}
	for _, p := range [][2]float64{{89, 0}, {-89, 0}, {10, 179}, {10, -179}} {
		if box, ok := OpenSkyBox(p[0], p[1], 100); ok {
			t.Errorf("%v: %+v", p, box)
		}
	}
}

func TestOpenSkyRowsAndUnits(t *testing.T) {
	t.Parallel()
	k := newSky(t)
	o := k.source(&clock{now: t0})
	for _, empty := range []string{`{"time":1000,"states":null}`, `{"time":1000,"states":[]}`} {
		k.set(func() { k.body = empty })
		if got := ask(t, o); got == nil || len(got) != 0 {
			t.Errorf("%s: %v", empty, got)
		}
	}
	k.set(func() {
		k.body = states(row("ABC123", 3, 1000, false), `["abc002"]`, `7`,
			strings.Replace(row("abc003", 1, 1000, false), `,20.5,`, `,"x",`, 1),
			row("~abc04", 1, 1000, false), row("abc005", 61, 1000, false), row("abc006", 1, 40000, false),
			row("abc007", 1, 1000, true), row("abc008", -1, 1000, false),
			`["abc009",null,null,999,null,20,10,null,false,null,null,null,null,null,null]`,
			row("abc010", -5000, 0, false))
	})
	got := ask(t, o)
	if len(got) != 2 {
		t.Fatalf("%+v", got)
	}
	by := map[string]Aircraft{got[0].Hex: got[0], got[1].Hex: got[1]}
	a, bare := by["abc123"], by["abc009"]
	if a.Flight != "TEST1" || a.Squawk != "1200" || a.Lat != 10.5 || a.Lon != 20.5 || *a.Altitude != 3281 ||
		*a.Speed != 194 || *a.Track != 90 || *a.VertRate != -984 || a.SeenPos != 3 || *a.Seen != 1 ||
		a.Registration != "" || a.Type != "" {
		t.Errorf("%+v", a)
	}
	if bare.SeenPos != 1 || bare.Altitude != nil || bare.Seen != nil || bare.Speed != nil {
		t.Errorf("%+v", bare)
	}
	for _, body := range []string{`{}`, `[]`, `<html>`} {
		k.set(func() { k.body = body })
		if _, err := o.Aircraft(context.Background(), 0, 0, 0); !errors.Is(err, errAnswer) {
			t.Errorf("%s: %v", body, err)
		}
	}
}

func TestOpenSkyKeepsPositionsForAWhile(t *testing.T) {
	t.Parallel()
	k := newSky(t)
	c := &clock{now: t0}
	o := k.source(c)
	k.set(func() {
		k.body = states(row("aaaaaa", 5, 1000, false), row("bbbbbb", 5, 1000, false), row("cccccc", 5, 1000, false))
	})
	ask(t, o)
	// One is gone, one has lost its position, one has landed.
	k.set(func() { k.body = states(row("bbbbbb", -1, 1000, false), row("cccccc", -1, 0, true)) })
	c.add(20 * time.Second)
	got := ask(t, o)
	if len(got) != 2 {
		t.Fatalf("%+v", got)
	}
	for _, a := range got {
		if a.SeenPos != 25 || a.Hex == "cccccc" || a.Lat != 10.5 {
			t.Errorf("%+v", a)
		}
		// The newer contact of the one still heard counts.
		if want := map[string]float64{"aaaaaa": 21, "bbbbbb": 1}[a.Hex]; *a.Seen != want {
			t.Errorf("%s seen %v", a.Hex, *a.Seen)
		}
	}
	c.add(35 * time.Second)
	if got = ask(t, o); len(got) != 2 || got[0].SeenPos != 60 {
		t.Errorf("at 60 s: %+v", got)
	}
	c.add(time.Second)
	if got = ask(t, o); len(got) != 0 || len(o.last) != 0 {
		t.Errorf("past 60 s: %+v", got)
	}
}

func TestOpenSkyToken(t *testing.T) {
	t.Parallel()
	k := newSky(t)
	c := &clock{now: t0}
	o := k.source(c)
	count := func() (tokens, requests int) {
		k.mu.Lock()
		defer k.mu.Unlock()
		return k.tokens, k.requests
	}
	want := func(tokens, requests int) {
		t.Helper()
		if a, b := count(); a != tokens || b != requests {
			t.Errorf("%d tokens, %d requests; want %d and %d", a, b, tokens, requests)
		}
	}
	ask(t, o)
	c.add(1769 * time.Second)
	ask(t, o)
	want(1, 2)
	c.add(time.Second) // 30 s before it expires
	ask(t, o)
	want(2, 3)
	k.set(func() { k.statuses = []int{401} })
	ask(t, o)
	want(3, 5)
	k.set(func() { k.statuses = []int{401, 401} })
	if _, err := o.Aircraft(context.Background(), 0, 0, 0); !errors.Is(err, errCredentials) {
		t.Errorf("401 twice: %v", err)
	}
	want(4, 7)
	k.set(func() { k.expiresIn = "" })
	ask(t, o)
	c.add(1769 * time.Second)
	ask(t, o)
	want(5, 9)
}

func TestOpenSkyRequestsTheBox(t *testing.T) {
	t.Parallel()
	var query atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			query.Store(r.URL.RawQuery)
		}
		write(t, w, `{"access_token":"x","time":1,"states":null}`)
	}))
	defer srv.Close()
	box, _ := OpenSkyBox(10.1, 20.1, 100)
	ask(t, NewOpenSky(OpenSkyOptions{AuthURL: srv.URL, APIURL: srv.URL, Box: box}))
	if got := query.Load(); got != "lamax=11.93&lamin=8.07&lomax=21.96&lomin=18.04" {
		t.Errorf("query %v", got)
	}
}

func TestOpenSkyErrorsAndSecrets(t *testing.T) {
	t.Parallel()
	var elsewhere atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { elsewhere.Add(1) }))
	defer other.Close()
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL, http.StatusTemporaryRedirect)
	}))
	defer redirect.Close()
	k := newSky(t)
	c := &clock{now: t0}
	for name, tt := range map[string]struct {
		change func()
		want   error
	}{
		"400":       {func() { k.tokenStatus = 400 }, errCredentials},
		"401":       {func() { k.tokenStatus = 401 }, errCredentials},
		"403":       {func() { k.tokenStatus = 403 }, errCredentials},
		"500":       {func() { k.tokenStatus = 500 }, statusError(500)},
		"data 503":  {func() { k.tokenStatus, k.statuses = 0, []int{503} }, statusError(503)},
		"their 429": {func() { k.statuses, k.headers["X-Rate-Limit-Retry-After-Seconds"] = []int{429}, "7200" }, tooMany{after: 2 * time.Hour}},
	} {
		k.set(func() { k.tokenStatus, k.statuses = 0, nil; tt.change() })
		if _, err := k.source(c).Aircraft(context.Background(), 0, 0, 0); !errors.Is(err, tt.want) {
			// The token counter of the stand-in runs on across sources.
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, urls := range [][2]string{{redirect.URL, k.URL}, {"http://127.0.0.1:1", k.URL}} {
		o := NewOpenSky(OpenSkyOptions{AuthURL: urls[0], APIURL: urls[1], ClientID: clientID, ClientSecret: clientSecret})
		if _, err := o.Aircraft(context.Background(), 0, 0, 0); !errors.Is(err, errUnreachable) {
			t.Errorf("%v: %v", urls, err)
		}
	}
	if elsewhere.Load() != 0 {
		t.Error("followed a redirect to another host")
	}
}

// skyRig runs a Service with an OpenSky source.
func skyRig(t *testing.T, k *sky, limit, cost int) *rig {
	t.Helper()
	r := newRig(t, limit)
	r.opts.Source = k.source(r.clock)
	r.opts.Name, r.opts.File, r.opts.Cost = OpenSkyName, OpenSkyFileName, cost
	r.opts.DayUnknown, r.opts.Allowance = true, OpenSkyCredits
	r.restart(false)
	return r
}

func TestOpenSkyQuota(t *testing.T) {
	t.Parallel()
	k := newSky(t)
	r := skyRig(t, k, 4000, 2)
	// A count of adsb.lol is left alone and not taken over.
	old := filepath.Join(r.opts.DataDir, FileName)
	if err := saveRecord(old, record{Block: block(t0), Used: 500}); err != nil {
		t.Fatal(err)
	}
	quota := func(got Response, limit, left int) {
		t.Helper()
		if got.Quota == nil || got.Quota.Limit != limit || got.Quota.Left != left || got.Quota.Resets != nil || got.Source != "OpenSky" {
			t.Errorf("%s %s %+v, want %d of %d", got.State, got.Source, got.Quota, left, limit)
		}
	}
	quota(r.get(), 2000, 1999)
	// Without a usable header the count goes on by itself.
	for _, step := range []struct {
		header string
		left   int
	}{{"3001", 1500}, {"soon", 1499}, {"3999", 1999}} {
		k.set(func() { k.headers["X-Rate-Limit-Remaining"] = step.header })
		r.clock.add(time.Minute)
		quota(r.get(), 2000, step.left)
	}
	k.set(func() { k.headers["X-Rate-Limit-Remaining"] = "1" })
	r.clock.add(time.Minute)
	got := r.get()
	quota(got, 2000, 0)
	if got.State != StateLimit || got.Resumes == nil {
		t.Errorf("%+v", got)
	}
	data, err := os.ReadFile(old)
	if err != nil || !strings.Contains(string(data), `"used":500`) {
		t.Errorf("%s %v", data, err)
	}
	r.restart(false)
	quota(r.get(), 2000, 0)
}

func TestOpenSkyOwnLimit(t *testing.T) {
	t.Parallel()
	k := newSky(t)
	k.headers["X-Rate-Limit-Remaining"] = "3999"
	r := skyRig(t, k, 10, 1)
	for range 3 {
		r.get()
		r.clock.add(time.Minute)
	}
	if got := r.get(); got.Quota.Left > 7 {
		t.Errorf("more left at OpenSky undid our own limit: %+v", got.Quota)
	}
	k.set(func() { k.headers["X-Rate-Limit-Remaining"] = "2" })
	r.clock.add(time.Minute)
	if got := r.get(); got.Quota.Left != 2 {
		t.Errorf("%+v", got.Quota)
	}
}

func TestOpenSkyTooMany(t *testing.T) {
	t.Parallel()
	k := newSky(t)
	r := skyRig(t, k, 4000, 1)
	k.headers["X-Rate-Limit-Remaining"] = "0"
	r.get()
	r.mu.Lock()
	r.count.Used = 0 // as if not yet known
	r.mu.Unlock()
	k.set(func() { k.statuses, k.headers["X-Rate-Limit-Retry-After-Seconds"] = []int{429}, "3600" })
	r.clock.add(time.Minute)
	got := r.get()
	if got.State != StateLimit || got.Quota.Left != 0 || got.Quota.Resets != nil || !got.Resumes.Equal(r.clock.Now().Add(time.Hour)) {
		t.Fatalf("%+v %+v", got, got.Quota)
	}
	k.set(func() { delete(k.headers, "X-Rate-Limit-Remaining") })
	r.clock.add(time.Hour)
	if got = r.get(); got.State != StateOK || got.Quota.Left != 3999 {
		t.Errorf("after the wait: %+v %+v", got, got.Quota)
	}
}

func TestOpenSkyRefusedCredentials(t *testing.T) {
	t.Parallel()
	k := newSky(t)
	k.tokenStatus = 401
	r := skyRig(t, k, 4000, 1)
	got := r.get()
	if got.State != StateUnavailable || got.Reason != ReasonCredentials || got.Refresh != 300 {
		t.Fatalf("%+v", got)
	}
	logs := r.logs.String()
	answer, err := json.Marshal(got)
	if err != nil || !strings.Contains(logs, "refused the credentials") {
		t.Fatalf("%v %s", err, logs)
	}
	for _, secret := range []string{clientSecret, clientID, "token1", "127.0.0.1"} {
		if strings.Contains(logs+string(answer), secret) {
			t.Errorf("%q shows: %s %s", secret, logs, answer)
		}
	}
	k.set(func() { k.tokenStatus = 0 })
	r.clock.add(299 * time.Second)
	if r.get().Reason != ReasonCredentials {
		t.Error("tried again early")
	}
	r.clock.add(time.Second)
	if got = r.get(); got.State != StateOK || got.Reason != "" {
		t.Errorf("%+v", got)
	}
}

func TestPlaceholderCallsignsFromBothSources(t *testing.T) {
	t.Parallel()
	for sent, want := range map[string]string{"0": "", "00000000": "", "0000 ": "", "N100": "N100", "0A1": "0A1"} {
		s, ok := parseState(json.RawMessage(strings.Replace(row("abc123", 1, 1000, false), "TEST1   ", sent, 1)), 1000)
		if !ok || s.aircraft.Flight != want {
			t.Errorf("OpenSky %q: %q", sent, s.aircraft.Flight)
		}
		a, ok := parseEntry([]byte(`{"hex":"abc123","flight":"` + sent + `","lat":10,"lon":20,"seen_pos":1}`))
		if !ok || a.Flight != want {
			t.Errorf("adsb.lol %q: %q", sent, a.Flight)
		}
	}
}
