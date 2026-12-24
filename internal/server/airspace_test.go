package server_test

import (
	"bytes"
	"compress/gzip"
	"net/http"
	"net/http/httptest"
	"testing"

	"adsb-explorer/internal/airspace"
	"adsb-explorer/internal/server"
)

type mapStub airspace.Response

func (m mapStub) Response() airspace.Response { return airspace.Response(m) }

func TestAirspaceAPI(t *testing.T) {
	var body bytes.Buffer
	z := gzip.NewWriter(&body)
	if _, err := z.Write([]byte(`{"available":true}`)); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	e := newEnv(t, func(o *server.Options) { o.Airspace = mapStub{Gzip: body.Bytes(), ETag: `W/"x"`} })
	cookie := e.session(t)
	if code := e.do("GET", "/api/airspace", "", nil).Code; code != 401 {
		t.Errorf("anonymous: %d", code)
	}
	get := func(header ...string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, "/api/airspace", nil)
		r.AddCookie(cookie)
		for i := 0; i < len(header); i += 2 {
			r.Header.Set(header[i], header[i+1])
		}
		w := httptest.NewRecorder()
		e.srv.ServeHTTP(w, r)
		return w
	}
	w := get("Accept-Encoding", "br, gzip")
	if w.Header().Get("Content-Encoding") != "gzip" || !bytes.Equal(w.Body.Bytes(), body.Bytes()) ||
		w.Header().Get("Cache-Control") != "private, no-cache" || w.Header().Get("ETag") != `W/"x"` {
		t.Errorf("compressed: %v", w.Header())
	}
	if w := get(); w.Body.String() != `{"available":true}` || w.Header().Get("Content-Encoding") != "" {
		t.Errorf("plain: %s %v", w.Body, w.Header())
	}
	for _, tag := range []string{`W/"x"`, `"y", "x"`} {
		if w := get("If-None-Match", tag); w.Code != 304 || w.Body.Len() != 0 {
			t.Errorf("%s: %d", tag, w.Code)
		}
	}

	none := newEnv(t)
	if w := none.do("GET", "/api/airspace", "", none.session(t)); w.Code != 200 || w.Body.String() != `{"available":false}` {
		t.Errorf("without a map: %d %s", w.Code, w.Body)
	}
}
