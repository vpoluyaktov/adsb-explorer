package server_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/coder/websocket"

	"adsb-explorer/internal/server"
)

type rawStub struct {
	batches chan []byte
	full    bool
}

func (r rawStub) Watch() (<-chan []byte, func(), bool) { return r.batches, func() {}, !r.full }

func TestRawSocket(t *testing.T) {
	batches := make(chan []byte, 1)
	batches <- []byte(`{"state":"ok"}`)
	e := newEnv(t, func(o *server.Options) { o.Raw = rawStub{batches: batches} })
	ts := listen(t, e)
	cookie := e.session(t)
	open := func(header http.Header) (*websocket.Conn, int) {
		conn, res, err := websocket.Dial(testContext(t), ts.URL+"/ws/raw", &websocket.DialOptions{HTTPHeader: header})
		if err == nil {
			t.Cleanup(func() { _ = conn.CloseNow() })
			return conn, http.StatusSwitchingProtocols
		}
		if res == nil {
			t.Fatal(err)
		}
		return nil, res.StatusCode
	}
	if _, code := open(nil); code != http.StatusUnauthorized {
		t.Errorf("anonymous: %d", code)
	}
	signedIn := http.Header{"Cookie": {cookie.String()}}
	foreign := signedIn.Clone()
	foreign.Set("Origin", "http://other.example")
	if _, code := open(foreign); code != http.StatusForbidden {
		t.Errorf("foreign origin: %d", code)
	}
	conn, _ := open(signedIn)
	if _, data, err := conn.Read(testContext(t)); err != nil || string(data) != `{"state":"ok"}` {
		t.Errorf("%s %v", data, err)
	}
	e.auth.Logout(cookie.Value)
	if _, _, err := conn.Read(testContext(t)); websocket.CloseStatus(err) != websocket.StatusPolicyViolation {
		t.Errorf("after logout: %v", err)
	}

	// Compressed for a browser that offers it, and only here.
	cookie = e.session(t)
	signedIn = http.Header{"Cookie": {cookie.String()}}
	offer := &websocket.DialOptions{HTTPHeader: signedIn, CompressionMode: websocket.CompressionContextTakeover}
	for path, want := range map[string]bool{"/ws/raw": true, "/ws": false} {
		conn, res, err := websocket.Dial(testContext(t), ts.URL+path, offer)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = conn.CloseNow() })
		extensions := res.Header.Get("Sec-WebSocket-Extensions")
		if strings.HasPrefix(extensions, "permessage-deflate") != want || strings.Contains(extensions, "no_context") {
			t.Errorf("%s: extensions %q", path, extensions)
		}
	}

	for name, raw := range map[string]server.RawFeed{"full": rawStub{full: true}, "absent": nil} {
		e := newEnv(t, func(o *server.Options) { o.Raw = raw })
		ts := listen(t, e)
		_, res, err := websocket.Dial(testContext(t), ts.URL+"/ws/raw",
			&websocket.DialOptions{HTTPHeader: http.Header{"Cookie": {e.session(t).String()}}})
		if err == nil || res == nil || res.StatusCode != http.StatusServiceUnavailable {
			t.Errorf("%s: %v", name, err)
		}
	}
}
