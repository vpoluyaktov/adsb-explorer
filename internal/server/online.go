package server

import (
	"context"
	"net/http"
	"time"

	"adsb-explorer/internal/auth"
	"adsb-explorer/internal/online"
)

// OnlineAircraft supplies aircraft from the online service; *online.Service
// implements it.
type OnlineAircraft interface {
	Get(ctx context.Context) online.Response
}

func (s *Server) handleOnline(w http.ResponseWriter, r *http.Request, _ string, _ auth.Session) {
	if s.opts.Online == nil {
		s.writeJSON(w, http.StatusOK, online.Off(time.Now()))
		return
	}
	s.writeJSON(w, http.StatusOK, s.opts.Online.Get(r.Context()))
}
