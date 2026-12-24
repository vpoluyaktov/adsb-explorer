package server

import (
	"errors"
	"math"
	"net/http"
	"strconv"

	"adsb-explorer/internal/auth"
)

// writeLimited answers a refused password check and reports whether it was one.
func (s *Server) writeLimited(w http.ResponseWriter, err error) bool {
	var limited *auth.RateLimitError
	if !errors.As(err, &limited) {
		return false
	}
	seconds := int(math.Ceil(limited.RetryAfter.Seconds()))
	w.Header().Set("Retry-After", strconv.Itoa(max(seconds, 1)))
	s.writeError(w, http.StatusTooManyRequests, "too many attempts")
	return true
}

var refusals = []struct {
	err    error
	status int
}{
	{auth.ErrNoSession, http.StatusUnauthorized},
	{auth.ErrForbidden, http.StatusForbidden},
	{auth.ErrWrongPassword, http.StatusForbidden},
	{auth.ErrNoSuchUser, http.StatusNotFound},
	{auth.ErrOwnAccount, http.StatusConflict},
	{auth.ErrUsernameTaken, http.StatusConflict},
	{auth.ErrTooManyUsers, http.StatusConflict},
	{auth.ErrInvalidUsername, http.StatusBadRequest},
	{auth.ErrInvalidRole, http.StatusBadRequest},
	{auth.ErrPasswordShort, http.StatusBadRequest},
	{auth.ErrPasswordLong, http.StatusBadRequest},
	{auth.ErrPasswordSame, http.StatusBadRequest},
	{auth.ErrPasswordName, http.StatusBadRequest},
}

// writeAccountError answers a failed account change.
func (s *Server) writeAccountError(w http.ResponseWriter, err error) {
	if s.writeLimited(w, err) {
		return
	}
	for _, refusal := range refusals {
		if errors.Is(err, refusal.err) {
			s.writeError(w, refusal.status, refusal.err.Error())
			return
		}
	}
	s.opts.Logger.Error("account change failed", "error", err)
	s.writeError(w, http.StatusInternalServerError, "internal error")
}

func (s *Server) handlePassword(w http.ResponseWriter, r *http.Request, token string, _ auth.Session) {
	var req struct {
		Current string `json:"current"`
		New     string `json:"new"`
	}
	if !decodeJSON(w, r, &req) || req.Current == "" {
		s.writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	if err := s.opts.Auth.ChangePassword(token, req.Current, req.New); err != nil {
		s.writeAccountError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleUsers(w http.ResponseWriter, _ *http.Request, _ string, _ auth.Session) {
	s.writeJSON(w, http.StatusOK, map[string][]auth.User{"users": s.opts.Auth.Users()})
}

type passwordResponse struct {
	User auth.User `json:"user"`
	// Password is a one-time password, shown here and nowhere else.
	Password string `json:"password"`
}

func (s *Server) handleCreateUser(w http.ResponseWriter, r *http.Request, _ string, sess auth.Session) {
	var req struct {
		Username string `json:"username"`
		Role     string `json:"role"`
	}
	if !decodeJSON(w, r, &req) {
		s.writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	user, password, err := s.opts.Auth.CreateUser(sess, req.Username, req.Role)
	if err != nil {
		s.writeAccountError(w, err)
		return
	}
	s.writeJSON(w, http.StatusCreated, passwordResponse{User: user, Password: password})
}

func (s *Server) handleUpdateUser(w http.ResponseWriter, r *http.Request, _ string, sess auth.Session) {
	var req struct {
		Role     *string `json:"role"`
		Disabled *bool   `json:"disabled"`
	}
	if !decodeJSON(w, r, &req) || (req.Role == nil && req.Disabled == nil) {
		s.writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	user, err := s.opts.Auth.UpdateUser(sess, r.PathValue("username"), req.Role, req.Disabled)
	if err != nil {
		s.writeAccountError(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, user)
}

func (s *Server) handleResetUser(w http.ResponseWriter, r *http.Request, _ string, sess auth.Session) {
	var req struct{}
	if !decodeJSON(w, r, &req) {
		s.writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	user, password, err := s.opts.Auth.ResetUser(sess, r.PathValue("username"))
	if err != nil {
		s.writeAccountError(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, passwordResponse{User: user, Password: password})
}

func (s *Server) handleDeleteUser(w http.ResponseWriter, r *http.Request, _ string, sess auth.Session) {
	if err := s.opts.Auth.DeleteUser(sess, r.PathValue("username")); err != nil {
		s.writeAccountError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
