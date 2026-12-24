package server

import (
	"context"
	"fmt"
	"net/http"

	"github.com/coder/websocket"

	"adsb-explorer/internal/auth"
)

// RawFeed supplies batches of received messages; *rawfeed.Hub implements it.
type RawFeed interface {
	// Watch returns ok false when too many are watching.
	Watch() (batches <-chan []byte, stop func(), ok bool)
}

func (s *Server) handleRawSocket(w http.ResponseWriter, r *http.Request, token string, sess auth.Session) {
	if !s.originAllowed(r) {
		s.writeError(w, http.StatusForbidden, "forbidden origin")
		return
	}
	if s.opts.Raw == nil {
		s.writeError(w, http.StatusServiceUnavailable, "raw data unavailable")
		return
	}
	batches, stop, ok := s.opts.Raw.Watch()
	if !ok {
		s.writeError(w, http.StatusServiceUnavailable, "too many watchers")
		return
	}
	defer stop()
	serveSocket(s, w, r, token, sess, batches, func(ctx context.Context, conn *websocket.Conn, data []byte) error {
		ctx, cancel := context.WithTimeout(ctx, writeTimeout)
		defer cancel()
		if err := conn.Write(ctx, websocket.MessageText, data); err != nil {
			return fmt.Errorf("write messages: %w", err)
		}
		return nil
	})
}
