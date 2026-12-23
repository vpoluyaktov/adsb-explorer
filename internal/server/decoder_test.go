package server_test

// Decoder actions go to fakes only; nothing here runs systemctl.

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"testing"

	"adsb-explorer/internal/auth"
	"adsb-explorer/internal/decoder"
	"adsb-explorer/internal/server"
)

type control struct {
	calls []string
	err   error
}

func (c *control) Start(context.Context) (decoder.State, error) {
	c.calls = append(c.calls, "start")
	return decoder.StateRunning, c.err
}

func (c *control) Stop(context.Context) (decoder.State, error) {
	c.calls = append(c.calls, "stop")
	return decoder.StateStopped, c.err
}

func withControl(c server.DecoderControl) func(*server.Options) {
	return func(o *server.Options) { o.Decoder = c }
}

func TestDecoderActions(t *testing.T) {
	var logs bytes.Buffer
	c := &control{}
	e := newEnv(t, withControl(c), func(o *server.Options) { o.Logger = slog.New(slog.NewTextHandler(&logs, nil)) })
	cookie := e.session(t)
	for action, want := range map[string]string{"start": `{"state":"running"}`, "stop": `{"state":"stopped"}`} {
		logs.Reset()
		c.calls = nil
		w := e.do("POST", "/api/decoder", `{"action":"`+action+`"}`, cookie)
		if w.Code != 200 || w.Body.String() != want || !slices.Equal(c.calls, []string{action}) {
			t.Errorf("%s: %d %s %v", action, w.Code, w.Body, c.calls)
		}
		if !strings.Contains(logs.String(), "action="+action) || !strings.Contains(logs.String(), "user=admin") {
			t.Errorf("%s not logged with the user: %s", action, &logs)
		}
	}
}

func TestDecoderRejections(t *testing.T) {
	const stop = `{"action":"stop"}`
	c := &control{}
	e := newEnv(t, withControl(c))
	cookie := e.session(t)
	contentType := func(v string) func(*http.Request) {
		return func(r *http.Request) { r.Header.Set("Content-Type", v) }
	}
	tests := []struct {
		name, body, contentType string
		cookie                  *http.Cookie
		status                  int
		want                    string
	}{
		{"anonymous", stop, "application/json", nil, 401, `{"error":"unauthorized"}`},
		{"bad session", stop, "application/json", &http.Cookie{Name: server.CookieName, Value: "x"}, 401, `{"error":"unauthorized"}`},
		// A cross-site form can send these without a preflight.
		{"form", stop, "application/x-www-form-urlencoded", cookie, 400, ""},
		{"text", stop, "text/plain", cookie, 400, ""},
		{"no content type", stop, "", cookie, 400, ""},
		{"empty", "", "application/json", cookie, 400, ""},
		{"malformed", "{", "application/json", cookie, 400, ""},
		{"null", "null", "application/json", cookie, 400, ""},
		{"no action", "{}", "application/json", cookie, 400, ""},
		{"restart", `{"action":"restart"}`, "application/json", cookie, 400, ""},
		{"case", `{"action":"Stop"}`, "application/json", cookie, 400, ""},
		{"injection", `{"action":"stop x.service"}`, "application/json", cookie, 400, ""},
		{"number", `{"action":1}`, "application/json", cookie, 400, ""},
		{"trailing", stop + stop, "application/json", cookie, 400, ""},
		{"too large", `{"action":"stop","x":"` + strings.Repeat("x", 8<<10) + `"}`, "application/json", cookie, 400, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := e.do("POST", "/api/decoder", tt.body, tt.cookie, contentType(tt.contentType))
			want := tt.want
			if want == "" {
				want = `{"error":"invalid request"}`
			}
			if w.Code != tt.status || w.Body.String() != want {
				t.Errorf("%d %s", w.Code, w.Body)
			}
		})
	}
	for _, method := range []string{"GET", "PUT", "DELETE"} {
		if code := e.do(method, "/api/decoder", stop, cookie).Code; code != 405 {
			t.Errorf("%s = %d", method, code)
		}
	}
	e.do("POST", "/api/logout", "", cookie)
	if code := e.do("POST", "/api/decoder", stop, cookie).Code; code != 401 {
		t.Errorf("after logout = %d", code)
	}
	if len(c.calls) != 0 {
		t.Errorf("rejected requests reached the decoder: %v", c.calls)
	}
}

type viewer struct{ server.Authenticator }

func (viewer) Session(string) (auth.Session, bool) {
	return auth.Session{Username: "guest", Role: "viewer"}, true
}

func TestDecoderRequiresAdmin(t *testing.T) {
	c := &control{}
	e := newEnv(t, withControl(c), func(o *server.Options) { o.Auth = viewer{o.Auth} })
	w := e.do("POST", "/api/decoder", `{"action":"stop"}`, &http.Cookie{Name: server.CookieName, Value: "v"})
	if w.Code != 403 || w.Body.String() != `{"error":"forbidden"}` || len(c.calls) != 0 {
		t.Errorf("%d %s %v", w.Code, w.Body, c.calls)
	}
}

func TestDecoderFailureHidesDetails(t *testing.T) {
	for name, c := range map[string]server.DecoderControl{
		"action error":   &control{err: errors.New("secret polkit detail")},
		"not configured": nil,
	} {
		e := newEnv(t, withControl(c))
		w := e.do("POST", "/api/decoder", `{"action":"start"}`, e.session(t))
		if w.Code != 502 || w.Body.String() != `{"error":"decoder control failed"}` {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}
}

// Request to command line, through the real Monitor with a fake runner.
func TestDecoderThroughMonitor(t *testing.T) {
	var calls []string
	monitor := decoder.NewMonitor(decoder.Systemctl{
		Run: func(_ context.Context, name string, args ...string) ([]byte, error) {
			calls = append(calls, name+" "+strings.Join(args, " "))
			return []byte("inactive\n"), nil
		},
	}, decoder.Options{})
	e := newEnv(t, withControl(monitor))
	w := e.do("POST", "/api/decoder", `{"action":"stop"}`, e.session(t))
	if w.Code != 200 || w.Body.String() != `{"state":"stopped"}` {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	want := []string{
		"systemctl --no-ask-password stop adsb-decoder.service",
		"systemctl is-active adsb-decoder.service",
	}
	if !slices.Equal(calls, want) {
		t.Errorf("calls = %q", calls)
	}
}
