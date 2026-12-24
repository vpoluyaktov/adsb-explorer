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
	// The batches repeat themselves and are large, so they are compressed with a
	// window kept across them. That costs 1.2 MB per watcher, of which there are
	// few. The other mode, without it, is the one iOS 15 failed on. A browser
	// that does not offer compression gets none.
	serveSocket(s, w, r, token, sess, websocket.CompressionContextTakeover, batches, func(ctx context.Context, conn *websocket.Conn, data []byte) error {
		ctx, cancel := context.WithTimeout(ctx, writeTimeout)
		defer cancel()
		if err := conn.Write(ctx, websocket.MessageText, data); err != nil {
			return fmt.Errorf("write messages: %w", err)
		}
		return nil
	})
}
