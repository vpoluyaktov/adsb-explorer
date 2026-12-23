// Package server exposes the HTTP API, static files and the WebSocket.
package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"math"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"adsb-explorer/internal/auth"
	"adsb-explorer/internal/feed"
)

const (
	// CookieName is the session cookie.
	CookieName = "adsb_session"

	maxLoginBody = 4 << 10
	csp          = "default-src 'self'; img-src 'self' data: https://tile.openstreetmap.org; connect-src 'self'"
)

// Authenticator manages logins and sessions; *auth.Service implements it.
type Authenticator interface {
	Login(username, password string) (string, auth.Session, error)
	Session(token string) (auth.Session, bool)
	Logout(token string)
}

// SnapshotProvider supplies aircraft snapshots; *feed.Feed implements it.
type SnapshotProvider interface {
	Snapshot() feed.Snapshot
	Trails() map[string][]feed.Point
	// Subscribe must deliver the latest snapshot immediately.
	Subscribe() (<-chan feed.Snapshot, func())
}

// Options configures a Server. Auth, Feed and Web are required.
type Options struct {
	Auth Authenticator
	Feed SnapshotProvider
	// Web holds the UI files under static/.
	Web            fs.FS
	AllowedOrigins []string
	Logger         *slog.Logger
	// PingInterval is the WebSocket ping period, 30s by default.
	PingInterval time.Duration
	// SessionCheckInterval is how often open WebSockets check for session
	// expiry, 1s by default.
	SessionCheckInterval time.Duration
}

// Server is the application's HTTP handler.
type Server struct {
	opts    Options
	handler http.Handler

	mu      sync.Mutex
	closed  bool
	closing chan struct{}
	sockets sync.WaitGroup
}

// New returns a Server.
func New(opts Options) (*Server, error) {
	if opts.Auth == nil || opts.Feed == nil || opts.Web == nil {
		return nil, errors.New("server: Auth, Feed and Web are required")
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	if opts.PingInterval <= 0 {
		opts.PingInterval = 30 * time.Second
	}
	if opts.SessionCheckInterval <= 0 {
		opts.SessionCheckInterval = time.Second
	}
	s := &Server{opts: opts, closing: make(chan struct{})}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.handleHealth)
	mux.HandleFunc("GET /login", s.handleLoginPage)
	mux.HandleFunc("POST /api/login", s.handleLogin)
	mux.HandleFunc("POST /api/logout", s.requireAuth(s.handleLogout))
	mux.HandleFunc("GET /static/{file...}", s.handleStatic)
	mux.HandleFunc("GET /{$}", s.handleIndex)
	mux.HandleFunc("GET /api/me", s.requireAuth(s.handleMe))
	mux.HandleFunc("GET /api/snapshot", s.requireAuth(s.handleSnapshot))
	mux.HandleFunc("GET /api/trails", s.requireAuth(s.handleTrails))
	mux.HandleFunc("GET /ws", s.requireAuth(s.handleWebSocket))
	s.handler = securityHeaders(mux)
	return s, nil
}

// ServeHTTP implements http.Handler.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.handler.ServeHTTP(w, r)
}

// Close closes all WebSockets and waits for their handlers to finish.
// http.Server.Shutdown does not do this for hijacked connections.
func (s *Server) Close() {
	s.mu.Lock()
	if !s.closed {
		s.closed = true
		close(s.closing)
	}
	s.mu.Unlock()
	s.sockets.Wait()
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", csp)
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

type authedHandler func(w http.ResponseWriter, r *http.Request, token string, sess auth.Session)

func (s *Server) authenticate(r *http.Request) (string, auth.Session, bool) {
	for _, c := range r.CookiesNamed(CookieName) {
		if sess, ok := s.opts.Auth.Session(c.Value); ok {
			return c.Value, sess, true
		}
	}
	return "", auth.Session{}, false
}

func (s *Server) requireAuth(next authedHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token, sess, ok := s.authenticate(r)
		if !ok {
			s.writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		next(w, r, token, sess)
	}
}

func (s *Server) writeJSON(w http.ResponseWriter, status int, v any) {
	body, err := json.Marshal(v)
	if err != nil {
		s.opts.Logger.Error("encode response", "error", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if _, err := w.Write(body); err != nil {
		s.opts.Logger.Debug("write response", "error", err)
	}
}

func (s *Server) writeError(w http.ResponseWriter, status int, message string) {
	s.writeJSON(w, status, map[string]string{"error": message})
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	s.writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleLoginPage(w http.ResponseWriter, r *http.Request) {
	s.serveFile(w, r, "static/login.html")
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := s.authenticate(r); !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	s.serveFile(w, r, "static/index.html")
}

func (s *Server) handleStatic(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("file")
	if name != "login.js" && name != "style.css" {
		if _, _, ok := s.authenticate(r); !ok {
			s.writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
	}
	if !fs.ValidPath(name) || name == "." {
		http.NotFound(w, r)
		return
	}
	s.serveFile(w, r, path.Join("static", name))
}

var contentTypes = map[string]string{
	".css":  "text/css; charset=utf-8",
	".html": "text/html; charset=utf-8",
	".js":   "text/javascript; charset=utf-8",
}

// serveFile serves a single file; directories are never listed.
func (s *Server) serveFile(w http.ResponseWriter, r *http.Request, name string) {
	info, err := fs.Stat(s.opts.Web, name)
	if errors.Is(err, fs.ErrNotExist) || (err == nil && info.IsDir()) {
		http.NotFound(w, r)
		return
	}
	var data []byte
	if err == nil {
		data, err = fs.ReadFile(s.opts.Web, name)
	}
	if err != nil {
		s.opts.Logger.Error("read static file", "file", name, "error", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	if ct, ok := contentTypes[path.Ext(name)]; ok {
		w.Header().Set("Content-Type", ct)
	}
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeContent(w, r, path.Base(name), time.Time{}, bytes.NewReader(data))
}

type userResponse struct {
	Username string `json:"username"`
	Role     string `json:"role"`
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		s.writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxLoginBody))
	if err := dec.Decode(&req); err != nil || req.Username == "" || req.Password == "" {
		s.writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		s.writeError(w, http.StatusBadRequest, "invalid request")
		return
	}

	token, sess, err := s.opts.Auth.Login(req.Username, req.Password)
	var limited *auth.RateLimitError
	switch {
	case errors.As(err, &limited):
		seconds := int(math.Ceil(limited.RetryAfter.Seconds()))
		w.Header().Set("Retry-After", strconv.Itoa(max(seconds, 1)))
		s.writeError(w, http.StatusTooManyRequests, "too many attempts")
	case errors.Is(err, auth.ErrInvalidCredentials):
		s.opts.Logger.Warn("failed login", "remote", r.RemoteAddr)
		s.writeError(w, http.StatusUnauthorized, "invalid credentials")
	case err != nil:
		s.opts.Logger.Error("login", "error", err)
		s.writeError(w, http.StatusInternalServerError, "internal error")
	default:
		http.SetCookie(w, sessionCookie(r, token, int(auth.SessionTTL.Seconds())))
		s.writeJSON(w, http.StatusOK, userResponse{Username: sess.Username, Role: sess.Role})
	}
}

func sessionCookie(r *http.Request, value string, maxAge int) *http.Cookie {
	return &http.Cookie{
		Name:     CookieName,
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		Secure:   r.TLS != nil || strings.EqualFold(firstValue(r.Header.Get("X-Forwarded-Proto")), "https"),
	}
}

// firstValue returns the first entry of a comma-separated header.
func firstValue(header string) string {
	first, _, _ := strings.Cut(header, ",")
	return strings.TrimSpace(first)
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request, token string, _ auth.Session) {
	s.opts.Auth.Logout(token)
	http.SetCookie(w, sessionCookie(r, "", -1))
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleMe(w http.ResponseWriter, _ *http.Request, _ string, sess auth.Session) {
	s.writeJSON(w, http.StatusOK, userResponse{Username: sess.Username, Role: sess.Role})
}

func (s *Server) handleSnapshot(w http.ResponseWriter, _ *http.Request, _ string, _ auth.Session) {
	s.writeJSON(w, http.StatusOK, s.opts.Feed.Snapshot())
}

type trailsResponse struct {
	Trails map[string][]feed.Point `json:"trails"`
}

func (s *Server) handleTrails(w http.ResponseWriter, _ *http.Request, _ string, _ auth.Session) {
	trails := s.opts.Feed.Trails()
	if trails == nil {
		trails = map[string][]feed.Point{}
	}
	s.writeJSON(w, http.StatusOK, trailsResponse{Trails: trails})
}
