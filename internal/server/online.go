package server

import (
	"context"
	"net/http"
	"time"

	"adsb-explorer/internal/auth"
	"adsb-explorer/internal/feed"
	"adsb-explorer/internal/online"
)

// OnlineAircraft supplies aircraft from the online service; *online.Service
// implements it.
type OnlineAircraft interface {
	Get(ctx context.Context) online.Response
	Trails() map[string][]feed.Point
}

func (s *Server) handleOnlineTrails(w http.ResponseWriter, _ *http.Request, _ string, _ auth.Session) {
	trails := map[string][]feed.Point{}
	if s.opts.Online != nil {
		trails = s.opts.Online.Trails()
	}
	s.writeJSON(w, http.StatusOK, trailsResponse{Trails: trails})
}

func (s *Server) handleOnline(w http.ResponseWriter, r *http.Request, _ string, _ auth.Session) {
	if s.opts.Online == nil {
		s.writeJSON(w, http.StatusOK, online.Off(time.Now()))
		return
	}
	s.writeJSON(w, http.StatusOK, s.opts.Online.Get(r.Context()))
}
