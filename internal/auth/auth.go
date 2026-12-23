// Package auth manages the admin account, sessions and login rate limiting.
package auth

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
)

const (
	// SessionTTL is the lifetime of a session.
	SessionTTL = 7 * 24 * time.Hour
	// MaxFailures failed logins within FailureWindow trigger a lockout.
	MaxFailures = 5
	// FailureWindow is the period over which failures are counted.
	FailureWindow = 15 * time.Minute
	// Lockout is how long logins are refused.
	Lockout = 15 * time.Minute
)

// ErrInvalidCredentials means the username or password is wrong.
var ErrInvalidCredentials = errors.New("invalid credentials")

// RateLimitError is returned while logins are locked out.
type RateLimitError struct {
	RetryAfter time.Duration
}

func (e *RateLimitError) Error() string { return "too many attempts" }

// Session is an authenticated session.
type Session struct {
	Username string
	Role     string
	Expires  time.Time
	// Done is closed when the session is logged out or found expired.
	Done <-chan struct{}
}

// Options configures a Service. All fields are optional.
type Options struct {
	Clock      func() time.Time
	Logger     *slog.Logger
	BcryptCost int
}

func (o Options) withDefaults() Options {
	if o.Clock == nil {
		o.Clock = time.Now
	}
	if o.Logger == nil {
		o.Logger = slog.Default()
	}
	if o.BcryptCost == 0 {
		o.BcryptCost = bcrypt.DefaultCost
	}
	return o
}

type session struct {
	Session
	done chan struct{}
}

// Service authenticates the admin user. Sessions live in memory.
type Service struct {
	creds credentials
	clock func() time.Time

	// loginMu serializes logins so concurrent guesses cannot bypass the limit.
	loginMu     sync.Mutex
	failures    []time.Time
	lockedUntil time.Time

	mu       sync.Mutex
	sessions map[string]session
}

// New loads the account from dataDir, generating it on first start.
func New(dataDir string, opts Options) (*Service, error) {
	opts = opts.withDefaults()
	if err := prepareDataDir(dataDir); err != nil {
		return nil, err
	}
	creds, err := loadCredentials(dataDir)
	if errors.Is(err, fs.ErrNotExist) {
		path, gerr := generateCredentials(dataDir, opts.BcryptCost)
		if gerr != nil {
			return nil, gerr
		}
		opts.Logger.Info("generated admin password", "file", path)
		creds, err = loadCredentials(dataDir)
	}
	if err != nil {
		return nil, err
	}
	return &Service{creds: creds, clock: opts.Clock, sessions: make(map[string]session)}, nil
}

// ResetPassword replaces the password and returns the file containing it.
func ResetPassword(dataDir string, opts Options) (string, error) {
	opts = opts.withDefaults()
	if err := prepareDataDir(dataDir); err != nil {
		return "", err
	}
	return generateCredentials(dataDir, opts.BcryptCost)
}

// Login verifies the password and creates a session. It returns
// ErrInvalidCredentials or a *RateLimitError on refusal.
func (s *Service) Login(username, password string) (string, Session, error) {
	s.loginMu.Lock()
	defer s.loginMu.Unlock()

	now := s.clock()
	if now.Before(s.lockedUntil) {
		return "", Session{}, &RateLimitError{RetryAfter: s.lockedUntil.Sub(now)}
	}

	// Always compare the hash so a wrong username takes as long as a wrong password.
	err := bcrypt.CompareHashAndPassword([]byte(s.creds.Hash), []byte(password))
	if err != nil && !errors.Is(err, bcrypt.ErrMismatchedHashAndPassword) && !errors.Is(err, bcrypt.ErrPasswordTooLong) {
		return "", Session{}, fmt.Errorf("verify password: %w", err)
	}
	if err != nil || username != s.creds.Username {
		s.recordFailure(now)
		return "", Session{}, ErrInvalidCredentials
	}

	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", Session{}, fmt.Errorf("generate session token: %w", err)
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	done := make(chan struct{})
	sess := session{
		Session: Session{Username: s.creds.Username, Role: s.creds.Role, Expires: now.Add(SessionTTL), Done: done},
		done:    done,
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	for t, old := range s.sessions {
		if !now.Before(old.Expires) {
			s.remove(t)
		}
	}
	s.sessions[token] = sess
	return token, sess.Session, nil
}

func (s *Service) recordFailure(now time.Time) {
	recent := s.failures[:0]
	for _, t := range s.failures {
		if now.Sub(t) < FailureWindow {
			recent = append(recent, t)
		}
	}
	s.failures = append(recent, now)
	if len(s.failures) >= MaxFailures {
		s.lockedUntil = now.Add(Lockout)
		s.failures = nil
	}
}

// Session returns the live session for token.
func (s *Service) Session(token string) (Session, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.sessions[token]
	if !ok {
		return Session{}, false
	}
	if !s.clock().Before(sess.Expires) {
		s.remove(token)
		return Session{}, false
	}
	return sess.Session, true
}

// Logout ends the session for token, if any.
func (s *Service) Logout(token string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.remove(token)
}

// remove requires s.mu.
func (s *Service) remove(token string) {
	if sess, ok := s.sessions[token]; ok {
		close(sess.done)
		delete(s.sessions, token)
	}
}
