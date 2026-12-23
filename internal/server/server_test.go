package server_test

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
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
	opts := server.Options{Auth: a, Feed: f, Web: web.FS, Logger: quiet, SessionCheckInterval: 5 * time.Millisecond}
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
		see = http.StatusSeeOther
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
		{"GET", "/", see, ok},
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
		{"GET", "/static/lib.js", no, ok},
		{"POST", "/ws", bad, bad},
		{"GET", "/ws", no, http.StatusUpgradeRequired},
		{"GET", "/static/login.js", ok, ok},
		{"GET", "/static/style.css", ok, ok},
		{"POST", "/static/style.css", bad, bad},
		{"GET", "/static/app.js", no, ok},
		{"GET", "/static/index.html", no, ok},
		{"GET", "/static/login.html", no, ok},
		{"GET", "/static/vendor/leaflet/leaflet.js", no, ok},
		{"GET", "/static/vendor/leaflet/images/marker-icon.png", no, ok},
		{"GET", "/static/", no, nf},
		{"GET", "/static/vendor", no, nf},
		{"GET", "/static/vendor/", no, nf},
		{"GET", "/static/missing.js", no, nf},
		{"GET", "/static/%2e%2e%2fembed.go", no, nf},
		{"GET", "/static/..%2f..%2fetc%2fpasswd", no, nf},
		{"GET", "/static/login.js%2f..%2fapp.js", no, nf},
		{"GET", "/nope", nf, nf},
		{"GET", "/api/nope", nf, nf},
		// {$} matches only the root.
		{"GET", "/index.html", nf, nf},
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
		{"me", e.do("GET", "/api/me", "", cookie), `{"username":"admin","role":"admin"}`},
		{"snapshot", e.do("GET", "/api/snapshot", "", cookie),
			`{"now":"2026-01-01T12:00:00Z","decoder":{"ok":true,"error":""},"location":{"lat":10.5,"lon":20.5},"aircraft":[]}`},
	}
	for _, tt := range tests {
		if got := tt.w.Body.String(); got != tt.want {
			t.Errorf("%s: %s", tt.name, got)
		}
		if ct := tt.w.Header().Get("Content-Type"); ct != "application/json" {
			t.Errorf("%s: Content-Type %q", tt.name, ct)
		}
	}
	if got := e.do("GET", "/", "", nil).Header().Get("Location"); got != "/login" {
		t.Errorf("Location = %q", got)
	}
}

func TestSecurityHeaders(t *testing.T) {
	e := newEnv(t)
	for _, path := range []string{"/", "/login", "/static/style.css", "/api/me", "/nope"} {
		h := e.do("GET", path, "", nil).Header()
		if got := h.Get("Content-Security-Policy"); got != "default-src 'self'; img-src 'self' data: https://tile.openstreetmap.org; connect-src 'self'" {
			t.Errorf("%s CSP = %q", path, got)
		}
		if got := h.Get("Referrer-Policy"); got != "strict-origin-when-cross-origin" {
			t.Errorf("%s Referrer-Policy = %q", path, got)
		}
	}
}

// The login page is shown to anonymous users, so everything it loads must be public.
func TestLoginPageAssetsArePublic(t *testing.T) {
	e := newEnv(t)
	page := e.do("GET", "/login", "", nil).Body.String()
	refs := regexp.MustCompile(`(?:src|href)="([^"]*)"`).FindAllStringSubmatch(page, -1)
	checked := 0
	for _, m := range refs {
		if strings.HasPrefix(m[1], "data:") {
			continue
		}
		checked++
		if code := e.do("GET", "/"+m[1], "", nil).Code; code != http.StatusOK {
			t.Errorf("%s = %d", m[1], code)
		}
	}
	if checked == 0 {
		t.Fatal("no assets found")
	}
}

func TestEveryEmbeddedFileIsServed(t *testing.T) {
	e := newEnv(t)
	cookie := e.session(t)
	types := map[string]string{".js": "text/javascript", ".css": "text/css", ".html": "text/html", ".png": "image/png"}
	err := fs.WalkDir(web.FS, "static", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		w := e.do("GET", "/"+path, "", cookie)
		want, err := fs.ReadFile(web.FS, path)
		if err != nil {
			return err
		}
		if w.Code != http.StatusOK || w.Body.String() != string(want) {
			t.Errorf("%s: status %d or wrong body", path, w.Code)
		}
		if ct, ok := types[filepath.Ext(path)]; ok && !strings.HasPrefix(w.Header().Get("Content-Type"), ct) {
			t.Errorf("%s: Content-Type %q", path, w.Header().Get("Content-Type"))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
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
			if w.Code != 200 || w.Body.String() != `{"username":"admin","role":"admin"}` {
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
