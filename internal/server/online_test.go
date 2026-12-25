package server_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"adsb-explorer/internal/feed"
	"adsb-explorer/internal/online"
	"adsb-explorer/internal/server"
)

type onlineStub struct{}

func (onlineStub) Get(context.Context) online.Response { return online.Off(time.Unix(0, 0)) }

func (onlineStub) Trails() map[string][]feed.Point {
	return map[string][]feed.Point{"abc124": {{T: 1, Lat: 10, Lon: 20}}}
}

func TestOnlineAPI(t *testing.T) {
	for _, available := range []bool{true, false} {
		e := newEnv(t, func(o *server.Options) {
			if available {
				o.Online = onlineStub{}
			}
		})
		if code := e.do("GET", "/api/online", "", nil).Code; code != 401 {
			t.Errorf("anonymous = %d", code)
		}
		cookie := e.session(t)
		w := e.do("GET", "/api/online", "", cookie)
		if w.Code != 200 || !strings.Contains(w.Body.String(), `"state":"off"`) || !strings.Contains(w.Body.String(), `"aircraft":[]`) {
			t.Errorf("%d %s", w.Code, w.Body)
		}
		if code := e.do("GET", "/api/online/trails", "", nil).Code; code != 401 {
			t.Errorf("anonymous trails = %d", code)
		}
		want := `{"trails":{}}`
		if available {
			want = `{"trails":{"abc124":[{"t":1,"lat":10,"lon":20}]}}`
		}
		if body := e.do("GET", "/api/online/trails", "", cookie).Body.String(); strings.TrimSpace(body) != want {
			t.Errorf("available %v: %s", available, body)
		}
		if me := e.do("GET", "/api/me", "", cookie).Body.String(); strings.Contains(me, `"online":true`) != available {
			t.Errorf("available %v: %s", available, me)
		}
	}
}
