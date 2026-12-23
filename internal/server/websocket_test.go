package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"adsb-explorer/internal/auth"
	"adsb-explorer/internal/feed"
	"adsb-explorer/internal/server"
)

func listen(t *testing.T, e *env) *httptest.Server {
	t.Helper()
	ts := httptest.NewServer(e.srv)
	t.Cleanup(func() {
		e.srv.Close()
		ts.Close()
	})
	return ts
}

func testContext(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func dial(t *testing.T, base string, cookie *http.Cookie, header http.Header) (*websocket.Conn, *http.Response, error) {
	t.Helper()
	if header == nil {
		header = http.Header{}
	}
	if cookie != nil {
		header.Set("Cookie", cookie.String())
	}
	conn, res, err := websocket.Dial(testContext(t), base+"/ws", &websocket.DialOptions{HTTPHeader: header, Host: header.Get("Host")})
	if conn != nil {
		t.Cleanup(func() { _ = conn.CloseNow() }) // usually closed already
	}
	return conn, res, err
}

func mustDial(t *testing.T, base string, cookie *http.Cookie) *websocket.Conn {
	t.Helper()
	conn, _, err := dial(t, base, cookie, nil)
	if err != nil {
		t.Fatal(err)
	}
	return conn
}

func read(t *testing.T, conn *websocket.Conn) feed.Snapshot {
	t.Helper()
	typ, data, err := conn.Read(testContext(t))
	if err != nil {
		t.Fatal(err)
	}
	if typ != websocket.MessageText {
		t.Fatalf("message type %v", typ)
	}
	var s feed.Snapshot
	if err := json.Unmarshal(data, &s); err != nil {
		t.Fatal(err)
	}
	return s
}

// closeStatus reads until the server closes the connection.
func closeStatus(t *testing.T, conn *websocket.Conn) websocket.StatusCode {
	t.Helper()
	ctx := testContext(t)
	for {
		if _, _, err := conn.Read(ctx); err != nil {
			if ctx.Err() != nil {
				t.Fatal("connection was not closed")
			}
			return websocket.CloseStatus(err)
		}
	}
}

func TestWebSocketDelivery(t *testing.T) {
	e := newEnv(t)
	ts := listen(t, e)
	cookie := e.session(t)
	a, b := mustDial(t, ts.URL, cookie), mustDial(t, ts.URL, cookie)
	for _, c := range []*websocket.Conn{a, b} {
		s := read(t, c)
		if !s.Decoder.OK || s.Aircraft == nil || len(s.Aircraft) != 0 {
			t.Fatalf("first snapshot %+v", s)
		}
	}
	for _, hex := range []string{"a1", "b2"} {
		e.src.set(hex)
		e.feed.Poll(context.Background())
		for _, c := range []*websocket.Conn{a, b} {
			if s := read(t, c); len(s.Aircraft) != 1 || s.Aircraft[0].Hex != hex {
				t.Fatalf("got %+v, want %s", s, hex)
			}
		}
	}
}

func TestWebSocketRequiresSession(t *testing.T) {
	e := newEnv(t)
	ts := listen(t, e)
	for name, cookie := range map[string]*http.Cookie{
		"none":  nil,
		"bogus": {Name: server.CookieName, Value: "bogus"},
	} {
		_, res, err := dial(t, ts.URL, cookie, nil)
		if err == nil || res == nil || res.StatusCode != 401 {
			t.Errorf("%s: res=%v err=%v", name, res, err)
		}
	}
}

func TestWebSocketClosesOnLogout(t *testing.T) {
	e := newEnv(t)
	ts := listen(t, e)
	mine, other := e.session(t), e.session(t)
	first, second, kept := mustDial(t, ts.URL, mine), mustDial(t, ts.URL, mine), mustDial(t, ts.URL, other)
	read(t, first)
	read(t, second)
	read(t, kept)

	req, err := http.NewRequest("POST", ts.URL+"/api/logout", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.AddCookie(mine)
	res, err := ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if err := res.Body.Close(); err != nil || res.StatusCode != 204 {
		t.Fatalf("logout %d %v", res.StatusCode, err)
	}
	for _, c := range []*websocket.Conn{first, second} {
		if got := closeStatus(t, c); got != websocket.StatusPolicyViolation {
			t.Errorf("close status %v", got)
		}
	}
	e.src.set("a1")
	e.feed.Poll(context.Background())
	if s := read(t, kept); len(s.Aircraft) != 1 {
		t.Errorf("other session stopped receiving: %+v", s)
	}
}

// Expiry must close the socket even if no new snapshot ever arrives.
func TestWebSocketClosesOnExpiry(t *testing.T) {
	e := newEnv(t)
	ts := listen(t, e)
	conn := mustDial(t, ts.URL, e.session(t))
	read(t, conn)
	e.clock.Advance(auth.SessionTTL)
	if got := closeStatus(t, conn); got != websocket.StatusPolicyViolation {
		t.Errorf("close status %v", got)
	}
}

func TestServerClose(t *testing.T) {
	e := newEnv(t)
	ts := listen(t, e)
	cookie := e.session(t)
	conn := mustDial(t, ts.URL, cookie)
	read(t, conn)

	status := make(chan websocket.StatusCode, 1)
	go func() {
		_, _, err := conn.Read(context.Background())
		status <- websocket.CloseStatus(err)
	}()
	done := make(chan struct{})
	go func() { e.srv.Close(); e.srv.Close(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Close hung")
	}
	if got := <-status; got != websocket.StatusGoingAway {
		t.Errorf("close status %v", got)
	}
	if _, res, err := dial(t, ts.URL, cookie, nil); err == nil || res == nil || res.StatusCode != 503 {
		t.Errorf("dial after Close: %v %v", res, err)
	}
}

func TestWebSocketPing(t *testing.T) {
	e := newEnv(t, func(o *server.Options) { o.PingInterval = 10 * time.Millisecond })
	ts := listen(t, e)
	pings := make(chan struct{}, 100)
	conn, _, err := websocket.Dial(testContext(t), ts.URL+"/ws", &websocket.DialOptions{
		HTTPHeader: http.Header{"Cookie": {e.session(t).String()}},
		OnPingReceived: func(context.Context, []byte) bool {
			select {
			case pings <- struct{}{}:
			default:
			}
			return true
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	// Pings are answered only while the client is reading.
	ctx, lost := context.WithCancel(testContext(t))
	defer lost()
	go func() {
		defer lost()
		for {
			if _, _, err := conn.Read(ctx); err != nil {
				return
			}
		}
	}()
	for range 3 {
		select {
		case <-pings:
		case <-ctx.Done():
			t.Fatal("pings stopped or connection closed")
		}
	}
	if err := conn.CloseNow(); err != nil {
		t.Log(err)
	}
}

func TestWebSocketOrigin(t *testing.T) {
	const internal = "10.0.0.5:8095"
	tests := []struct {
		name, origin, forwardedHost string
		allowed                     []string
		ok                          bool
	}{
		{"no origin", "", "", nil, true},
		{"same host", "http://" + internal, "", nil, true},
		{"same host, TLS proxy", "https://" + internal, "", nil, true},
		{"forwarded host", "https://adsb.example.com", "adsb.example.com", nil, true},
		{"forwarded host list", "https://adsb.example.com", "adsb.example.com, inner", nil, true},
		{"forwarded host case", "https://ADSB.example.com", "adsb.example.com", nil, true},
		{"allowed host", "https://adsb.example.com", "", []string{"adsb.example.com"}, true},
		{"allowed origin", "https://adsb.example.com", "", []string{"https://adsb.example.com/"}, true},
		{"proxy without forwarded host", "https://adsb.example.com", "", nil, false},
		{"foreign", "https://evil.example", "adsb.example.com", []string{"adsb.example.com"}, false},
		{"suffix", "https://adsb.example.com.evil.example", "adsb.example.com", nil, false},
		{"other port", "http://10.0.0.5:9", "", nil, false},
		{"null", "null", "", nil, false},
		{"garbage", "://", "", nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newEnv(t, func(o *server.Options) { o.AllowedOrigins = tt.allowed })
			ts := listen(t, e)
			h := http.Header{"Host": {internal}}
			if tt.origin != "" {
				h.Set("Origin", tt.origin)
			}
			if tt.forwardedHost != "" {
				h.Set("X-Forwarded-Host", tt.forwardedHost)
			}
			_, res, err := dial(t, ts.URL, e.session(t), h)
			if tt.ok && err != nil {
				t.Errorf("rejected: %v", err)
			}
			if !tt.ok && (err == nil || res == nil || res.StatusCode != 403) {
				t.Errorf("accepted or wrong status: %v %v", res, err)
			}
		})
	}
}

// End to end through a proxy that rewrites Host and sets X-Forwarded-Host.
func TestWebSocketThroughReverseProxy(t *testing.T) {
	e := newEnv(t)
	backend := listen(t, e)
	target, err := url.Parse(backend.URL)
	if err != nil {
		t.Fatal(err)
	}
	proxy := httptest.NewServer(&httputil.ReverseProxy{Rewrite: func(r *httputil.ProxyRequest) {
		r.SetURL(target)
		r.SetXForwarded()
	}})
	t.Cleanup(proxy.Close)

	origin := "http://" + strings.TrimPrefix(proxy.URL, "http://")
	conn, _, err := dial(t, proxy.URL, e.session(t), http.Header{"Origin": {origin}})
	if err != nil {
		t.Fatal(err)
	}
	if s := read(t, conn); !s.Decoder.OK {
		t.Errorf("%+v", s)
	}
	if err := conn.Close(websocket.StatusNormalClosure, ""); err != nil {
		t.Error(err)
	}
}
