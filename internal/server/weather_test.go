package server_test

import (
	"strings"
	"testing"

	"adsb-explorer/internal/server"
	"adsb-explorer/internal/weather"
)

type weatherStub weather.Report

func (w weatherStub) Get() weather.Report { return weather.Report(w) }

func TestWeatherAPI(t *testing.T) {
	for _, tt := range []struct {
		provider server.WeatherProvider
		want     string
	}{
		{nil, `{"available":false}`},
		{weatherStub{Available: true, Station: "KXXX", Altimeter: 29.92, ObservedAt: 1767268800, Source: weather.Source},
			`{"available":true,"station":"KXXX","altimeter":29.92,"observed_at":1767268800,"source":"Aviation Weather Center"}`},
	} {
		e := newEnv(t, func(o *server.Options) { o.Weather = tt.provider })
		if code := e.do("GET", "/api/weather", "", nil).Code; code != 401 {
			t.Errorf("anonymous = %d", code)
		}
		w := e.do("GET", "/api/weather", "", e.session(t))
		if w.Code != 200 || strings.TrimSpace(w.Body.String()) != tt.want || w.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%d %s %v", w.Code, w.Body, w.Header())
		}
	}
}
