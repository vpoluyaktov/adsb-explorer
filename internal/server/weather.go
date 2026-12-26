package server

import (
	"net/http"

	"adsb-explorer/internal/auth"
	"adsb-explorer/internal/weather"
)

// WeatherProvider supplies the pressure at the primary airport;
// *weather.Service implements it.
type WeatherProvider interface {
	Get() weather.Report
}

func (s *Server) handleWeather(w http.ResponseWriter, _ *http.Request, _ string, _ auth.Session) {
	var report weather.Report
	if s.opts.Weather != nil {
		report = s.opts.Weather.Get()
	}
	w.Header().Set("Cache-Control", "no-store")
	s.writeJSON(w, http.StatusOK, report)
}
