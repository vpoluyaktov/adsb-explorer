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
	Trails(long map[string]bool) map[string][]feed.Point
	// Source names the service that is asked.
	Source() string
}

func (s *Server) handleOnlineTrails(w http.ResponseWriter, _ *http.Request, _ string, _ auth.Session) {
	trails := map[string][]feed.Point{}
	if s.opts.Online != nil {
		// An aircraft the receiver has a trail of gets its online trail for as
		// long. Read first: the two services never hold both locks.
		long := map[string]bool{}
		for hex := range s.opts.Feed.Trails() {
			long[hex] = true
		}
		trails = s.opts.Online.Trails(long)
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
