// Package server exposes the HTTP API, the web UI and the WebSocket.
package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"path"
	"strings"
	"sync"
	"time"

	"adsb-explorer/internal/auth"
	"adsb-explorer/internal/feed"
)

const (
	// CookieName is the session cookie.
	CookieName = "adsb_session"

	maxRequestBody = 4 << 10
	csp            = "default-src 'self'; img-src 'self' data: blob: https://tile.openstreetmap.org; connect-src 'self' https://tile.openstreetmap.org"
)

// Authenticator manages logins and sessions; *auth.Service implements it.
type Authenticator interface {
	Login(username, password string) (string, auth.Session, error)
	Session(token string) (auth.Session, bool)
	Logout(token string)
	ChangePassword(token, current, next string) error
	Users() []auth.User
	CreateUser(actor auth.Session, username, role string) (auth.User, string, error)
	UpdateUser(actor auth.Session, username string, role *string, disabled *bool) (auth.User, error)
	ResetUser(actor auth.Session, username string) (auth.User, string, error)
	DeleteUser(actor auth.Session, username string) error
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
	// Web holds the built UI under dist/. It may be empty apart from dist itself.
	Web fs.FS
	// Decoder is optional; without it decoder actions fail.
	Decoder DecoderControl
	// Lookup is optional; without it lookups are reported as disabled.
	Lookup Lookuper
	// History is optional; without it history is unavailable.
	History Historian
	// Flights is optional; without it flight search is unavailable.
	Flights FlightHistory
	// Airspace is optional; without it there is no map.
	Airspace AirspaceProvider
	// Replay is optional; without it there is no replay.
	Replay Replayer
	// Weather is optional; without it no pressure is known.
	Weather WeatherProvider
	// Online is optional; without it the feature is off.
	Online OnlineAircraft
	// Raw is optional; without it there is no raw data.
	Raw RawFeed
	// TimeZone defines the days of date filters; nil means local time.
	TimeZone *time.Location
	// ZoneName is the IANA name of TimeZone, told to clients; "" if unknown.
	ZoneName       string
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

	// replays holds a place for each replay answer being built.
	replays chan struct{}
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
	s := &Server{opts: opts, closing: make(chan struct{}), replays: make(chan struct{}, replaysAtOnce)}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.handleHealth)
	mux.HandleFunc("GET /login", s.handleIndex)
	mux.HandleFunc("POST /api/login", s.handleLogin)
	mux.HandleFunc("POST /api/logout", s.requireSession(s.handleLogout))
	mux.HandleFunc("POST /api/password", s.requireSession(s.handlePassword))
	mux.HandleFunc("GET /{$}", s.handleIndex)
	mux.HandleFunc("GET /api/me", s.requireSession(s.handleMe))
	mux.HandleFunc("GET /api/users", s.requireAdmin(s.handleUsers))
	mux.HandleFunc("POST /api/users", s.requireAdmin(s.handleCreateUser))
	mux.HandleFunc("PATCH /api/users/{username}", s.requireAdmin(s.handleUpdateUser))
	mux.HandleFunc("POST /api/users/{username}/password", s.requireAdmin(s.handleResetUser))
	mux.HandleFunc("DELETE /api/users/{username}", s.requireAdmin(s.handleDeleteUser))
	mux.HandleFunc("GET /api/snapshot", s.requireAuth(s.handleSnapshot))
	mux.HandleFunc("GET /api/trails", s.requireAuth(s.handleTrails))
	mux.HandleFunc("POST /api/decoder", s.requireAdmin(s.handleDecoder))
	mux.HandleFunc("GET /api/lookup/{hex}", s.requireAuth(s.handleLookup))
	mux.HandleFunc("GET /api/history", s.requireAuth(s.handleHistory))
	mux.HandleFunc("GET /api/flights", s.requireAuth(s.handleFlights))
	mux.HandleFunc("GET /api/flights/{id}", s.requireAuth(s.handleFlight))
	mux.HandleFunc("GET /api/online", s.requireAuth(s.handleOnline))
	mux.HandleFunc("GET /api/online/trails", s.requireAuth(s.handleOnlineTrails))
	mux.HandleFunc("GET /api/replay", s.requireAuth(s.handleReplay))
	mux.HandleFunc("GET /api/replay/activity", s.requireAuth(s.handleActivity))
	mux.HandleFunc("GET /api/replay/days", s.requireAuth(s.handleReplayDays))
	mux.HandleFunc("GET /api/airspace", s.requireAuth(s.handleAirspace))
	mux.HandleFunc("GET /api/weather", s.requireAuth(s.handleWeather))
	mux.HandleFunc("GET /ws/raw", s.requireAuth(s.handleRawSocket))
	mux.HandleFunc("GET /ws", s.requireAuth(s.handleWebSocket))
	if err := s.routeUIFiles(mux); err != nil {
		return nil, err
	}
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

// requireSession admits any session, also one that must change its password.
func (s *Server) requireSession(next authedHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token, sess, ok := s.authenticate(r)
		if !ok {
			s.writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		next(w, r, token, sess)
	}
}

// requireAuth admits a session whose user has chosen a password.
func (s *Server) requireAuth(next authedHandler) http.HandlerFunc {
	return s.requireSession(func(w http.ResponseWriter, r *http.Request, token string, sess auth.Session) {
		if sess.MustChangePassword {
			s.writeError(w, http.StatusForbidden, "password change required")
			return
		}
		next(w, r, token, sess)
	})
}

func (s *Server) requireAdmin(next authedHandler) http.HandlerFunc {
	return s.requireAuth(func(w http.ResponseWriter, r *http.Request, token string, sess auth.Session) {
		if sess.Role != auth.RoleAdmin {
			s.writeError(w, http.StatusForbidden, "forbidden")
			return
		}
		next(w, r, token, sess)
	})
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

const (
	uiDir     = "dist"
	indexFile = uiDir + "/index.html"
	// assetDir holds files whose names carry a content hash.
	assetDir = uiDir + "/assets/"
	notBuilt = "The web UI was not built. Run \"make build\" and restart."
)

// routeUIFiles registers one route per top-level entry of the built UI. A
// catch-all route would turn 405 responses of the API into 404.
func (s *Server) routeUIFiles(mux *http.ServeMux) error {
	entries, err := fs.ReadDir(s.opts.Web, uiDir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("server: read web UI: %w", err)
	}
	if _, err := fs.Stat(s.opts.Web, indexFile); err != nil {
		s.opts.Logger.Warn("web UI not built", "error", err)
	}
	for _, entry := range entries {
		name := entry.Name()
		switch {
		case strings.HasPrefix(name, "."), strings.ContainsAny(name, "{}"):
		case name == "api", name == "ws", name == "healthz", name == "login":
		case entry.IsDir():
			mux.HandleFunc("GET /"+name+"/{file...}", s.handleUIFile)
		default:
			mux.HandleFunc("GET /"+name, s.handleUIFile)
		}
	}
	return nil
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	if _, err := fs.Stat(s.opts.Web, indexFile); errors.Is(err, fs.ErrNotExist) {
		http.Error(w, notBuilt, http.StatusServiceUnavailable)
		return
	}
	s.serveFile(w, r, indexFile)
}

func (s *Server) handleUIFile(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(r.URL.Path, "/")
	if !fs.ValidPath(name) {
		http.NotFound(w, r)
		return
	}
	s.serveFile(w, r, path.Join(uiDir, name))
}

var contentTypes = map[string]string{
	".css":         "text/css; charset=utf-8",
	".html":        "text/html; charset=utf-8",
	".ico":         "image/x-icon",
	".js":          "text/javascript; charset=utf-8",
	".mjs":         "text/javascript; charset=utf-8",
	".png":         "image/png",
	".svg":         "image/svg+xml",
	".webmanifest": "application/manifest+json",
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
	cacheControl := "no-cache"
	if strings.HasPrefix(name, assetDir) {
		cacheControl = "public, max-age=31536000, immutable"
	}
	w.Header().Set("Cache-Control", cacheControl)
	http.ServeContent(w, r, path.Base(name), time.Time{}, bytes.NewReader(data))
}

type userResponse struct {
	Username           string `json:"username"`
	Role               string `json:"role"`
	MustChangePassword bool   `json:"must_change_password"`
	// Online is set when online aircraft are available.
	Online       bool   `json:"online,omitempty"`
	OnlineSource string `json:"online_source,omitempty"`
}

func (s *Server) describeSession(sess auth.Session) userResponse {
	res := userResponse{Username: sess.Username, Role: sess.Role, MustChangePassword: sess.MustChangePassword}
	if s.opts.Online != nil {
		res.Online, res.OnlineSource = true, s.opts.Online.Source()
	}
	return res
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if !decodeJSON(w, r, &req) || req.Username == "" || req.Password == "" {
		s.writeError(w, http.StatusBadRequest, "invalid request")
		return
	}

	token, sess, err := s.opts.Auth.Login(req.Username, req.Password)
	switch {
	case s.writeLimited(w, err):
	case errors.Is(err, auth.ErrInvalidCredentials):
		s.opts.Logger.Warn("failed login", "remote", r.RemoteAddr)
		s.writeError(w, http.StatusUnauthorized, "invalid credentials")
	case err != nil:
		s.opts.Logger.Error("login", "error", err)
		s.writeError(w, http.StatusInternalServerError, "internal error")
	default:
		http.SetCookie(w, sessionCookie(r, token, int(auth.SessionTTL.Seconds())))
		s.writeJSON(w, http.StatusOK, s.describeSession(sess))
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
	s.writeJSON(w, http.StatusOK, s.describeSession(sess))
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
