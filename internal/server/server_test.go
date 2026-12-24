package server_test

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"golang.org/x/crypto/bcrypt"

	"adsb-explorer/internal/aircraft"
	"adsb-explorer/internal/auth"
	"adsb-explorer/internal/config"
	"adsb-explorer/internal/feed"
	"adsb-explorer/internal/server"
	"adsb-explorer/web"
)

var t0 = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

type clock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *clock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

type source struct {
	mu    sync.Mutex
	clock *clock
	hexes []string
	list  []aircraft.Aircraft
}

func (s *source) Read(context.Context) (aircraft.Frame, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f := aircraft.Frame{Now: s.clock.Now(), Aircraft: []aircraft.Aircraft{}}
	for _, h := range s.hexes {
		f.Aircraft = append(f.Aircraft, aircraft.Aircraft{Hex: h})
	}
	f.Aircraft = append(f.Aircraft, s.list...)
	return f, nil
}

func (s *source) setPositions(list ...aircraft.Aircraft) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.list = list
}

func (s *source) set(hexes ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.hexes = hexes
}

const (
	indexHTML = "<!doctype html><title>fake UI</title>"
	assetJS   = "/assets/index-abc123.js"
)

// fakeUI mimics a built dist directory, so tests never need Node.
func fakeUI() fstest.MapFS {
	file := func(s string) *fstest.MapFile { return &fstest.MapFile{Data: []byte(s)} }
	return fstest.MapFS{
		"dist/.gitkeep":                 file(""),
		"dist/index.html":               file(indexHTML),
		"dist/assets/index-abc123.js":   file("js"),
		"dist/assets/index-abc123.css":  file("css"),
		"dist/assets/marker-abc123.png": file("png"),
		"dist/icon.svg":                 file("svg"),
		"dist/apple-touch-icon.png":     file("png"),
		"dist/manifest.webmanifest":     file("{}"),
		// Names that must not shadow application routes.
		"dist/api/me":  file("shadow"),
		"dist/ws":      file("shadow"),
		"dist/healthz": file("shadow"),
		"dist/login":   file("shadow"),
		"secret.txt":   file("outside dist"),
	}
}

type env struct {
	srv      *server.Server
	auth     *auth.Service
	feed     *feed.Feed
	src      *source
	clock    *clock
	password string
}

func newEnv(t *testing.T, modify ...func(*server.Options)) *env {
	t.Helper()
	quiet := slog.New(slog.DiscardHandler)
	c := &clock{now: t0}
	dir := t.TempDir()
	a, err := auth.New(dir, auth.Options{Clock: c.Now, BcryptCost: bcrypt.MinCost, Logger: quiet})
	if err != nil {
		t.Fatal(err)
	}
	password, err := os.ReadFile(filepath.Join(dir, auth.PasswordFile))
	if err != nil {
		t.Fatal(err)
	}
	src := &source{clock: c}
	f := feed.New(src, feed.Options{Clock: c.Now, Logger: quiet, Location: &config.Location{Lat: 10.5, Lon: 20.5}})
	f.Poll(context.Background())
	opts := server.Options{Auth: a, Feed: f, Web: fakeUI(), Logger: quiet, SessionCheckInterval: 5 * time.Millisecond}
	for _, m := range modify {
		m(&opts)
	}
	srv, err := server.New(opts)
	if err != nil {
		t.Fatal(err)
	}
	return &env{srv: srv, auth: a, feed: f, src: src, clock: c, password: strings.TrimSpace(string(password))}
}

func (e *env) session(t *testing.T) *http.Cookie {
	t.Helper()
	token, _, err := e.auth.Login("admin", e.password)
	if err != nil {
		t.Fatal(err)
	}
	return &http.Cookie{Name: server.CookieName, Value: token}
}

func (e *env) do(method, target string, body string, cookie *http.Cookie, modify ...func(*http.Request)) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, target, strings.NewReader(body))
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	if cookie != nil {
		r.AddCookie(cookie)
	}
	for _, m := range modify {
		m(r)
	}
	w := httptest.NewRecorder()
	e.srv.ServeHTTP(w, r)
	return w
}

func (e *env) credentials() string {
	return `{"username":"admin","password":"` + e.password + `"}`
}

func TestNewRequiresDependencies(t *testing.T) {
	if _, err := server.New(server.Options{}); err == nil {
		t.Error("want error")
	}
}

func TestRoutes(t *testing.T) {
	e := newEnv(t)
	cookie := e.session(t)
	const (
		ok  = http.StatusOK
		no  = http.StatusUnauthorized
		bad = http.StatusMethodNotAllowed
		nf  = http.StatusNotFound
	)
	tests := []struct {
		method, path string
		anon, authed int
	}{
		{"GET", "/healthz", ok, ok},
		{"HEAD", "/healthz", ok, ok},
		{"POST", "/healthz", bad, bad},
		{"GET", "/login", ok, ok},
		{"POST", "/login", bad, bad},
		{"GET", "/api/login", bad, bad},
		{"DELETE", "/api/login", bad, bad},
		{"GET", "/api/logout", bad, bad},
		{"GET", "/", ok, ok},
		{"POST", "/", bad, bad},
		{"GET", "/api/me", no, ok},
		{"POST", "/api/me", bad, bad},
		{"GET", "/api/snapshot", no, ok},
		{"DELETE", "/api/snapshot", bad, bad},
		{"GET", "/api/trails", no, ok},
		{"HEAD", "/api/trails", no, ok},
		{"POST", "/api/trails", bad, bad},
		{"DELETE", "/api/trails", bad, bad},
		{"GET", "/api/trails/", nf, nf},
		{"GET", "/static/lib.js", nf, nf},
		{"GET", "/api/history", no, http.StatusServiceUnavailable},
		{"GET", "/api/lookup/abc123", no, ok},
		{"DELETE", "/api/history", bad, bad},
		{"GET", "/api/flights", no, http.StatusServiceUnavailable},
		{"GET", "/api/flights/1", no, http.StatusServiceUnavailable},
		{"POST", "/api/flights", bad, bad},
		{"GET", "/api/decoder", bad, bad},
		{"DELETE", "/api/decoder", bad, bad},
		{"POST", "/api/decoder", no, http.StatusBadRequest},
		{"POST", "/ws", bad, bad},
		{"GET", "/ws", no, http.StatusUpgradeRequired},
		{"GET", "/index.html", ok, ok},
		{"GET", assetJS, ok, ok},
		{"HEAD", assetJS, ok, ok},
		{"POST", assetJS, bad, bad},
		{"GET", "/icon.svg", ok, ok},
		{"POST", "/icon.svg", bad, bad},
		{"GET", "/manifest.webmanifest", ok, ok},
		{"GET", "/assets/", nf, nf},
		{"GET", "/assets/missing.js", nf, nf},
		{"GET", "/assets/%2e%2e%2f%2e%2e%2fsecret.txt", nf, nf},
		{"GET", "/assets/..%2f..%2fsecret.txt", nf, nf},
		{"GET", "/secret.txt", nf, nf},
		{"GET", "/.gitkeep", nf, nf},
		{"GET", "/static/app.js", nf, nf},
		{"GET", "/static/login.js", nf, nf},
		{"GET", "/nope", nf, nf},
		{"GET", "/api/nope", nf, nf},
	}
	for _, tt := range tests {
		t.Run(tt.method+" "+tt.path, func(t *testing.T) {
			if got := e.do(tt.method, tt.path, "", nil).Code; got != tt.anon {
				t.Errorf("anonymous = %d, want %d", got, tt.anon)
			}
			if got := e.do(tt.method, tt.path, "", cookie).Code; got != tt.authed {
				t.Errorf("authenticated = %d, want %d", got, tt.authed)
			}
		})
	}
}

func TestResponses(t *testing.T) {
	e := newEnv(t)
	cookie := e.session(t)
	tests := []struct {
		name string
		w    *httptest.ResponseRecorder
		want string
	}{
		{"health", e.do("GET", "/healthz", "", nil), `{"status":"ok"}`},
		{"unauthorized", e.do("GET", "/api/me", "", nil), `{"error":"unauthorized"}`},
		{"bad cookie", e.do("GET", "/api/me", "", &http.Cookie{Name: server.CookieName, Value: "x"}), `{"error":"unauthorized"}`},
		{"me", e.do("GET", "/api/me", "", cookie), `{"username":"admin","role":"admin","must_change_password":false}`},
		{"snapshot", e.do("GET", "/api/snapshot", "", cookie),
			`{"now":"2026-01-01T12:00:00Z","decoder":{"ok":true,"error":"","state":"unknown"},"location":{"lat":10.5,"lon":20.5},"aircraft":[]}`},
	}
	for _, tt := range tests {
		if got := tt.w.Body.String(); got != tt.want {
			t.Errorf("%s: %s", tt.name, got)
		}
		if ct := tt.w.Header().Get("Content-Type"); ct != "application/json" {
			t.Errorf("%s: Content-Type %q", tt.name, ct)
		}
	}
}

// directives splits a CSP into sorted source lists.
func directives(policy string) map[string][]string {
	out := map[string][]string{}
	for _, d := range strings.Split(policy, ";") {
		if f := strings.Fields(d); len(f) > 0 {
			out[f[0]] = slices.Sorted(slices.Values(f[1:]))
		}
	}
	return out
}

func TestSecurityHeaders(t *testing.T) {
	e := newEnv(t)
	for _, path := range []string{"/", "/login", assetJS, "/icon.svg", "/api/me", "/nope"} {
		h := e.do("GET", path, "", nil).Header()
		if got := directives(h.Get("Content-Security-Policy")); !maps.EqualFunc(got, map[string][]string{
			"default-src": {"'self'"},
			"img-src":     {"'self'", "blob:", "data:", "https://tile.openstreetmap.org"},
			"connect-src": {"'self'", "https://tile.openstreetmap.org"},
		}, slices.Equal) {
			t.Errorf("%s CSP = %q", path, got)
		}
		if got := h.Get("Referrer-Policy"); got != "strict-origin-when-cross-origin" {
			t.Errorf("%s Referrer-Policy = %q", path, got)
		}
	}
}

func TestUIFiles(t *testing.T) {
	e := newEnv(t)
	const immutable = "public, max-age=31536000, immutable"
	tests := []struct{ path, body, contentType, cache string }{
		{"/", indexHTML, "text/html; charset=utf-8", "no-cache"},
		{"/login", indexHTML, "text/html; charset=utf-8", "no-cache"},
		{"/index.html", indexHTML, "text/html; charset=utf-8", "no-cache"},
		{assetJS, "js", "text/javascript; charset=utf-8", immutable},
		{"/assets/index-abc123.css", "css", "text/css; charset=utf-8", immutable},
		{"/assets/marker-abc123.png", "png", "image/png", immutable},
		{"/icon.svg", "svg", "image/svg+xml", "no-cache"},
		{"/apple-touch-icon.png", "png", "image/png", "no-cache"},
		{"/manifest.webmanifest", "{}", "application/manifest+json", "no-cache"},
	}
	for _, tt := range tests {
		w := e.do("GET", tt.path, "", nil)
		if w.Code != 200 || w.Body.String() != tt.body {
			t.Errorf("%s: %d %q", tt.path, w.Code, w.Body)
		}
		if got := w.Header().Get("Content-Type"); got != tt.contentType {
			t.Errorf("%s: Content-Type %q", tt.path, got)
		}
		if got := w.Header().Get("Cache-Control"); got != tt.cache {
			t.Errorf("%s: Cache-Control %q", tt.path, got)
		}
	}
	if got := e.do("GET", "/assets/missing.js", "", nil).Header().Get("Cache-Control"); strings.Contains(got, "immutable") {
		t.Errorf("a missing asset must not be cached: %q", got)
	}
}

func TestNoDirectoryListing(t *testing.T) {
	e := newEnv(t)
	for _, path := range []string{"/assets", "/assets/", "/api/"} {
		w := e.do("GET", path, "", nil)
		if w.Code == 200 || strings.Contains(w.Body.String(), "abc123") {
			t.Errorf("%s: %d %q", path, w.Code, w.Body)
		}
	}
}

func TestUINotBuilt(t *testing.T) {
	for name, ui := range map[string]fstest.MapFS{
		"only gitkeep": {"dist/.gitkeep": &fstest.MapFile{}},
		"empty":        {},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, func(o *server.Options) { o.Web = ui })
			for _, path := range []string{"/", "/login"} {
				w := e.do("GET", path, "", nil)
				if w.Code != 503 || !strings.Contains(w.Body.String(), "not built") {
					t.Errorf("%s: %d %q", path, w.Code, w.Body)
				}
			}
			for path, want := range map[string]int{
				"/healthz": 200, "/api/me": 401, "/ws": 401, "/.gitkeep": 404, "/assets/x.js": 404,
			} {
				if got := e.do("GET", path, "", nil).Code; got != want {
					t.Errorf("%s = %d, want %d", path, got, want)
				}
			}
		})
	}
}

// The embedded tree is accepted whether or not the UI has been built.
func TestEmbeddedUI(t *testing.T) {
	e := newEnv(t, func(o *server.Options) { o.Web = web.FS })
	if code := e.do("GET", "/", "", nil).Code; code != 200 && code != 503 {
		t.Errorf("/ = %d", code)
	}
}

func TestLoginErrors(t *testing.T) {
	tests := []struct {
		name, contentType, body string
		status                  int
	}{
		{"no content type", "", `{"username":"a","password":"b"}`, 400},
		{"form", "application/x-www-form-urlencoded", "username=a&password=b", 400},
		{"text/plain", "text/plain", `{"username":"a","password":"b"}`, 400},
		{"empty body", "application/json", "", 400},
		{"malformed", "application/json", "{", 400},
		{"array", "application/json", "[]", 400},
		{"null", "application/json", "null", 400},
		{"no password", "application/json", `{"username":"admin"}`, 400},
		{"no username", "application/json", `{"password":"x"}`, 400},
		{"trailing data", "application/json", `{"username":"a","password":"b"}{}`, 400},
		{"too large", "application/json", `{"username":"a","password":"` + strings.Repeat("x", 8<<10) + `"}`, 400},
		{"wrong", "application/json", `{"username":"admin","password":"x"}`, 401},
		{"charset", "application/json; charset=utf-8", `{"username":"admin","password":"x"}`, 401},
	}
	bodies := map[int]string{400: `{"error":"invalid request"}`, 401: `{"error":"invalid credentials"}`}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newEnv(t)
			w := e.do("POST", "/api/login", tt.body, nil, func(r *http.Request) {
				r.Header.Set("Content-Type", tt.contentType)
			})
			if w.Code != tt.status || w.Body.String() != bodies[tt.status] {
				t.Errorf("%d %s", w.Code, w.Body)
			}
			if len(w.Result().Cookies()) != 0 {
				t.Error("cookie set on failure")
			}
		})
	}
}

func TestLoginRateLimit(t *testing.T) {
	e := newEnv(t)
	wrong := `{"username":"admin","password":"x"}`
	for i := range 5 {
		// Client address headers must not give a fresh budget.
		w := e.do("POST", "/api/login", wrong, nil, func(r *http.Request) {
			r.Header.Set("X-Forwarded-For", "192.0.2."+string(rune('1'+i)))
		})
		if w.Code != 401 {
			t.Fatalf("attempt %d = %d", i+1, w.Code)
		}
	}
	w := e.do("POST", "/api/login", e.credentials(), nil)
	if w.Code != 429 || w.Body.String() != `{"error":"too many attempts"}` || w.Header().Get("Retry-After") != "900" {
		t.Errorf("%d %q %s", w.Code, w.Header().Get("Retry-After"), w.Body)
	}
	e.clock.Advance(15*time.Minute - time.Millisecond)
	if got := e.do("POST", "/api/login", wrong, nil).Header().Get("Retry-After"); got != "1" {
		t.Errorf("Retry-After = %q, want rounded up to 1", got)
	}
	e.clock.Advance(time.Millisecond)
	if w := e.do("POST", "/api/login", e.credentials(), nil); w.Code != 200 {
		t.Errorf("after lockout = %d", w.Code)
	}
}

func TestLoginCookie(t *testing.T) {
	tests := []struct {
		name   string
		modify func(*http.Request)
		secure bool
	}{
		{"plain", func(*http.Request) {}, false},
		{"TLS", func(r *http.Request) { r.TLS = &tls.ConnectionState{} }, true},
		{"proxy https", func(r *http.Request) { r.Header.Set("X-Forwarded-Proto", "https") }, true},
		{"proxy http", func(r *http.Request) { r.Header.Set("X-Forwarded-Proto", "http") }, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newEnv(t)
			w := e.do("POST", "/api/login", e.credentials(), nil, tt.modify)
			if w.Code != 200 || w.Body.String() != `{"username":"admin","role":"admin","must_change_password":false}` {
				t.Fatalf("%d %s", w.Code, w.Body)
			}
			cookies := w.Result().Cookies()
			if len(cookies) != 1 {
				t.Fatalf("cookies = %v", cookies)
			}
			c := cookies[0]
			if c.Name != "adsb_session" || !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || c.Path != "/" ||
				c.Domain != "" || c.Secure != tt.secure || c.MaxAge != 7*24*3600 {
				t.Errorf("cookie %+v", c)
			}
			if code := e.do("GET", "/api/me", "", c).Code; code != 200 {
				t.Errorf("cookie does not authenticate: %d", code)
			}
		})
	}
}

func TestLogoutAndExpiry(t *testing.T) {
	e := newEnv(t)
	first, second := e.session(t), e.session(t)
	w := e.do("POST", "/api/logout", "", first)
	if w.Code != 204 || w.Body.Len() != 0 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	cleared := w.Result().Cookies()
	if len(cleared) != 1 || cleared[0].MaxAge >= 0 || cleared[0].Value != "" {
		t.Errorf("cookie not cleared: %v", cleared)
	}
	if code := e.do("GET", "/api/me", "", first).Code; code != 401 {
		t.Errorf("logged out session = %d", code)
	}
	if code := e.do("POST", "/api/logout", "", first).Code; code != 401 {
		t.Errorf("second logout = %d", code)
	}
	if code := e.do("GET", "/api/me", "", second).Code; code != 200 {
		t.Errorf("other session = %d", code)
	}
	e.clock.Advance(auth.SessionTTL)
	if code := e.do("GET", "/api/me", "", second).Code; code != 401 {
		t.Errorf("expired session = %d", code)
	}
}

// A stale cookie sent ahead of the live one must not hide it.
func TestDuplicateCookies(t *testing.T) {
	e := newEnv(t)
	live := e.session(t)
	w := e.do("GET", "/api/me", "", &http.Cookie{Name: server.CookieName, Value: "stale"}, func(r *http.Request) {
		r.AddCookie(live)
	})
	if w.Code != 200 {
		t.Errorf("status %d", w.Code)
	}
}

func TestSnapshotDecodes(t *testing.T) {
	e := newEnv(t)
	e.src.set("a1")
	e.feed.Poll(context.Background())
	res := e.do("GET", "/api/snapshot", "", e.session(t)).Result()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	var s feed.Snapshot
	if err := json.Unmarshal(body, &s); err != nil {
		t.Fatal(err)
	}
	if len(s.Aircraft) != 1 || s.Aircraft[0].Hex != "a1" {
		t.Errorf("%+v", s)
	}
}

func TestTrailsAPI(t *testing.T) {
	e := newEnv(t)
	cookie := e.session(t)
	get := func() string {
		w := e.do("GET", "/api/trails", "", cookie)
		if w.Code != 200 || w.Header().Get("Content-Type") != "application/json" {
			t.Fatalf("%d %q", w.Code, w.Header().Get("Content-Type"))
		}
		return w.Body.String()
	}
	if got := get(); got != `{"trails":{}}` {
		t.Errorf("empty: %s", got)
	}
	if got := e.do("GET", "/api/trails", "", nil).Body.String(); got != `{"error":"unauthorized"}` {
		t.Errorf("anonymous: %s", got)
	}

	lat, lon, alt, age := 10.6, 20.6, 3850.0, 2.0
	e.src.setPositions(
		aircraft.Aircraft{Hex: "abc123", Lat: &lat, Lon: &lon, Altitude: &alt, SeenPos: &age},
		aircraft.Aircraft{Hex: "def456", Lat: &lat, Lon: &lon, OnGround: true},
		aircraft.Aircraft{Hex: "fed789", Lat: &lat, Lon: &lon},
		aircraft.Aircraft{Hex: "nopos1"},
	)
	e.feed.Poll(context.Background())
	now := t0.Unix()
	want := fmt.Sprintf(`{"trails":{"abc123":[{"t":%d,"lat":10.6,"lon":20.6,"alt":3850}],`+
		`"def456":[{"t":%d,"lat":10.6,"lon":20.6,"alt":0}],"fed789":[{"t":%d,"lat":10.6,"lon":20.6}]}}`,
		now-2, now, now)
	if got := get(); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	// The client needs seen_pos to stamp points the way the server does.
	body := e.do("GET", "/api/snapshot", "", cookie).Body.String()
	if strings.Contains(body, "trail") || strings.Count(body, `"seen_pos":2`) != 1 {
		t.Errorf("snapshot must carry seen_pos and no trails: %s", body)
	}

	// Trails expire on read even if the feed stops polling.
	e.clock.Advance(10*time.Minute + time.Second)
	if got := get(); got != `{"trails":{}}` {
		t.Errorf("expired: %s", got)
	}
}
