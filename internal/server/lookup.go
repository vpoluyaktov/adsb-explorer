package server

import (
	"context"
	"net/http"

	"adsb-explorer/internal/aircraft"
	"adsb-explorer/internal/auth"
	"adsb-explorer/internal/history"
	"adsb-explorer/internal/lookup"
)

// Lookuper resolves aircraft and routes; *lookup.Service implements it.
type Lookuper interface {
	Lookup(ctx context.Context, hex, callsign string) lookup.Response
}

// Historian reports reception history; *history.Store implements it.
type Historian interface {
	Report(ctx context.Context) (history.Report, error)
}

func (s *Server) handleLookup(w http.ResponseWriter, r *http.Request, _ string, _ auth.Session) {
	hex, callsign := r.PathValue("hex"), r.URL.Query().Get("callsign")
	if !lookup.ValidHex(hex) || (callsign != "" && !lookup.ValidCallsign(callsign)) {
		s.writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	// No route for a placeholder.
	callsign = aircraft.Callsign(callsign)
	if s.opts.Lookup == nil {
		s.writeJSON(w, http.StatusOK, lookup.Disabled())
		return
	}
	s.writeJSON(w, http.StatusOK, s.opts.Lookup.Lookup(r.Context(), hex, callsign))
}

func (s *Server) handleHistory(w http.ResponseWriter, r *http.Request, _ string, _ auth.Session) {
	if s.opts.History == nil {
		s.writeError(w, http.StatusServiceUnavailable, "history unavailable")
		return
	}
	report, err := s.opts.History.Report(r.Context())
	if err != nil {
		s.opts.Logger.Error("history", "error", err)
		s.writeError(w, http.StatusServiceUnavailable, "history unavailable")
		return
	}
	s.writeJSON(w, http.StatusOK, struct {
		history.Report
		TimeZone string `json:"time_zone,omitempty"`
	}{report, s.opts.ZoneName})
}
