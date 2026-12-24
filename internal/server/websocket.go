package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/coder/websocket"

	"adsb-explorer/internal/auth"
	"adsb-explorer/internal/feed"
)

const writeTimeout = 10 * time.Second

func (s *Server) originAllowed(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true // not a browser; the session cookie is still required
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	if strings.EqualFold(u.Host, r.Host) || strings.EqualFold(u.Host, firstValue(r.Header.Get("X-Forwarded-Host"))) {
		return true
	}
	for _, allowed := range s.opts.AllowedOrigins {
		allowed = strings.TrimSuffix(allowed, "/")
		if strings.EqualFold(allowed, origin) || strings.EqualFold(allowed, u.Host) {
			return true
		}
	}
	return false
}

// track registers a socket unless the server is closing.
func (s *Server) track() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return false
	}
	s.sockets.Add(1)
	return true
}

func (s *Server) handleWebSocket(w http.ResponseWriter, r *http.Request, token string, sess auth.Session) {
	if !s.originAllowed(r) {
		s.writeError(w, http.StatusForbidden, "forbidden origin")
		return
	}
	updates, unsubscribe := s.opts.Feed.Subscribe()
	defer unsubscribe()
	serveSocket(s, w, r, token, sess, updates, send)
}

type writer[T any] func(context.Context, *websocket.Conn, T) error

// serveSocket upgrades a request whose origin was checked and writes what
// arrives on updates until the client, the session or the server ends.
func serveSocket[T any](s *Server, w http.ResponseWriter, r *http.Request, token string, sess auth.Session,
	updates <-chan T, write writer[T],
) {
	if !s.track() {
		s.writeError(w, http.StatusServiceUnavailable, "shutting down")
		return
	}
	defer s.sockets.Done()

	// The origin was verified above, including the proxy's forwarded host.
	// No compression: iPhone Safari drops compressed connections.
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true, CompressionMode: websocket.CompressionDisabled})
	if err != nil {
		s.opts.Logger.Debug("websocket accept", "error", err)
		return
	}
	defer func() {
		// Fails harmlessly when the connection is already closed.
		if err := conn.CloseNow(); err != nil {
			s.opts.Logger.Debug("websocket close", "error", err)
		}
	}()

	ctx := conn.CloseRead(r.Context())
	if err := stream(ctx, s, conn, token, sess, updates, write); err != nil {
		s.opts.Logger.Debug("websocket ended", "error", err)
	}
}

func stream[T any](ctx context.Context, s *Server, conn *websocket.Conn, token string, sess auth.Session,
	updates <-chan T, write writer[T],
) error {
	ping := time.NewTicker(s.opts.PingInterval)
	defer ping.Stop()
	check := time.NewTicker(s.opts.SessionCheckInterval)
	defer check.Stop()

	alive := func() bool {
		_, ok := s.opts.Auth.Session(token)
		return ok
	}
	ended := func() error {
		return conn.Close(websocket.StatusPolicyViolation, "session ended")
	}

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-s.closing:
			return conn.Close(websocket.StatusGoingAway, "server shutting down")
		case <-sess.Done:
			return ended()
		case <-check.C:
			if !alive() {
				return ended()
			}
		case update := <-updates:
			if !alive() {
				return ended()
			}
			if err := write(ctx, conn, update); err != nil {
				return err
			}
		case <-ping.C:
			pingCtx, cancel := context.WithTimeout(ctx, writeTimeout)
			err := conn.Ping(pingCtx)
			cancel()
			if err != nil {
				return fmt.Errorf("ping: %w", err)
			}
		}
	}
}

func send(ctx context.Context, conn *websocket.Conn, snap feed.Snapshot) error {
	data, err := json.Marshal(snap)
	if err != nil {
		return fmt.Errorf("encode snapshot: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	if err := conn.Write(ctx, websocket.MessageText, data); err != nil {
		return fmt.Errorf("write snapshot: %w", err)
	}
	return nil
}
