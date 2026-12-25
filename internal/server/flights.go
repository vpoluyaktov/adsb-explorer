package server

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"

	"adsb-explorer/internal/auth"
	"adsb-explorer/internal/history"
)

// FlightHistory finds recorded flights; *history.Store implements it.
type FlightHistory interface {
	Search(ctx context.Context, q history.Query) (history.Page, error)
	Flight(ctx context.Context, id int64) (history.FlightTrack, error)
}

func (s *Server) handleFlights(w http.ResponseWriter, r *http.Request, _ string, _ auth.Session) {
	if s.opts.Flights == nil {
		s.writeError(w, http.StatusServiceUnavailable, "history unavailable")
		return
	}
	// Not r.URL.Query(), which drops what it cannot decode and so would widen
	// the search.
	values, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		s.writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	query, err := history.ParseQuery(values, s.opts.TimeZone)
	if err != nil {
		s.writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	page, err := s.opts.Flights.Search(r.Context(), query)
	if err != nil {
		s.opts.Logger.Error("search flights", "error", err)
		s.writeError(w, http.StatusServiceUnavailable, "history unavailable")
		return
	}
	s.writeJSON(w, http.StatusOK, struct {
		history.Page
		TimeZone string `json:"time_zone,omitempty"`
	}{page, s.opts.ZoneName})
}

func (s *Server) handleFlight(w http.ResponseWriter, r *http.Request, _ string, _ auth.Session) {
	if s.opts.Flights == nil {
		s.writeError(w, http.StatusServiceUnavailable, "history unavailable")
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		s.writeError(w, http.StatusNotFound, "not found")
		return
	}
	flight, err := s.opts.Flights.Flight(r.Context(), id)
	switch {
	case errors.Is(err, history.ErrNotFound):
		s.writeError(w, http.StatusNotFound, "not found")
	case err != nil:
		s.opts.Logger.Error("read flight", "error", err)
		s.writeError(w, http.StatusServiceUnavailable, "history unavailable")
	default:
		s.writeJSON(w, http.StatusOK, flight)
	}
}
