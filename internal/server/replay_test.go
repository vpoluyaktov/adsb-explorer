package server_test

import (
	"compress/gzip"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"adsb-explorer/internal/auth"
	"adsb-explorer/internal/history"
	"adsb-explorer/internal/server"
)

type replayStub struct {
	settled bool
	err     error
}

func (s replayStub) Replay(_ context.Context, from, to time.Time) (history.Replay, error) {
	return history.Replay{From: from.UTC(), To: to.UTC(), Flights: []history.ReplayFlight{}, Settled: s.settled}, s.err
}

func (s replayStub) Activity(_ context.Context, from, to time.Time) (history.Activity, error) {
	return history.Activity{From: from.UTC(), To: to.UTC(), Step: 300, Counts: []int{3}}, s.err
}

const hour = "/api/replay?from=2026-01-01T12:00:00Z&to=2026-01-01T13:00:00Z"

func (s replayStub) Days(context.Context) (history.Days, error) {
	return history.Days{Days: []string{"2026-01-01"}}, s.err
}

func TestReplayAPI(t *testing.T) {
	e := newEnv(t, func(o *server.Options) { o.Replay, o.ZoneName = replayStub{settled: true}, "America/New_York" })
	admin := e.session(t)
	_, password, err := e.auth.CreateUser(e.admin(), "anna", auth.RoleViewer)
	if err != nil {
		t.Fatal(err)
	}
	token, _, err := e.auth.Login("anna", password)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.auth.ChangePassword(token, password, "a longer password"); err != nil {
		t.Fatal(err)
	}
	viewer := &http.Cookie{Name: server.CookieName, Value: token}
	activity := "/api/replay/activity?from=2026-11-01T04:00:00Z&to=2026-11-02T05:00:00Z"
	for _, path := range []string{hour, activity, "/api/replay/days"} {
		if code := e.do("GET", path, "", nil).Code; code != 401 {
			t.Errorf("anonymous %s = %d", path, code)
		}
	}
	w := e.do("GET", hour, "", admin)
	want := `{"from":"2026-01-01T12:00:00Z","to":"2026-01-01T13:00:00Z","flights":[],"time_zone":"America/New_York"}`
	if w.Code != 200 || strings.TrimSpace(w.Body.String()) != want || w.Header().Get("Cache-Control") != "private, max-age=3600" ||
		w.Header().Get("Content-Encoding") != "" {
		t.Errorf("%d %s %v", w.Code, w.Body, w.Header())
	}
	want = `{"from":"2026-11-01T04:00:00Z","to":"2026-11-02T05:00:00Z","step":300,"counts":[3],"time_zone":"America/New_York"}`
	if w = e.do("GET", activity, "", admin); w.Code != 200 || w.Body.String() != want {
		t.Errorf("%d %s", w.Code, w.Body)
	}
	for _, path := range []string{hour, activity, "/api/replay/days"} {
		if code := e.do("GET", path, "", viewer).Code; code != 200 {
			t.Errorf("viewer %s = %d", path, code)
		}
	}
	want = `{"days":["2026-01-01"],"time_zone":"America/New_York"}`
	if w = e.do("GET", "/api/replay/days", "", admin); w.Code != 200 || w.Body.String() != want {
		t.Errorf("%d %s", w.Code, w.Body)
	}
	for _, query := range []string{"", "from=2026-01-01T12:00:00Z", "to=2026-01-01T12:00:00Z",
		"from=2026-01-01&to=2026-01-02", "from=x&to=y", "from=2026-01-01T12:00:00Z&to=2026-01-01T12:00:00Z",
		"from=2026-01-01T13:00:00Z&to=2026-01-01T12:00:00Z", "from=2026-01-01T12:00:00Z&to=2026-01-01T14:00:01Z",
		"from=2026-01-01T12:00:00Z&to=2026-01-01T13:00:00Z&x=%zz"} {
		if code := e.do("GET", "/api/replay?"+query, "", admin).Code; code != 400 {
			t.Errorf("%q = %d", query, code)
		}
	}
	if code := e.do("GET", "/api/replay/activity?from=2026-01-01T00:00:00Z&to=2026-01-02T01:00:01Z", "", admin).Code; code != 400 {
		t.Errorf("over 25 h = %d", code)
	}
}

func TestReplayUnavailableAndCompressed(t *testing.T) {
	for _, provider := range []server.Replayer{nil, replayStub{err: errors.New("broken")}} {
		e := newEnv(t, func(o *server.Options) { o.Replay = provider })
		cookie := e.session(t)
		for _, path := range []string{hour, "/api/replay/days", "/api/replay/activity?from=2026-01-01T00:00:00Z&to=2026-01-02T00:00:00Z"} {
			if w := e.do("GET", path, "", cookie); w.Code != 503 || strings.Contains(w.Body.String(), "broken") {
				t.Errorf("%d %s", w.Code, w.Body)
			}
		}
	}
	e := newEnv(t, func(o *server.Options) { o.Replay = replayStub{} })
	req := httptest.NewRequest("GET", hour, nil)
	req.AddCookie(e.session(t))
	req.Header.Set("Accept-Encoding", "gzip")
	w := httptest.NewRecorder()
	e.srv.ServeHTTP(w, req)
	z, err := gzip.NewReader(w.Body)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(z)
	if err != nil || !strings.Contains(string(body), `"flights":[]`) || w.Header().Get("Cache-Control") != "no-store" ||
		w.Header().Get("Content-Encoding") != "gzip" {
		t.Errorf("%s %v %v", body, err, w.Header())
	}
}
