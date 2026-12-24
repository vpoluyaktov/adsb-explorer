package auth

import (
	"errors"
	"fmt"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
)

const (
	// MaxFailures failed checks for one username within FailureWindow lock it.
	MaxFailures = 5
	// FailureWindow is the period over which failures are counted.
	FailureWindow = 15 * time.Minute
	// Lockout is how long a locked username is refused.
	Lockout = 15 * time.Minute

	// maxTracked is out of reach: checks run one at a time, too slowly to fill
	// it within FailureWindow.
	maxTracked = 100_000
	sweepEvery = time.Minute
	// maxWaiting password checks may wait for the running one.
	maxWaiting = 10
	busyRetry  = 5 * time.Second
	// maxKey bounds a tracked name; no real username is this long.
	maxKey = 64
)

// ErrInvalidCredentials means the username or password is wrong.
var ErrInvalidCredentials = errors.New("invalid credentials")

// RateLimitError is returned while password checks are refused.
type RateLimitError struct {
	RetryAfter time.Duration
}

func (e *RateLimitError) Error() string { return "too many attempts" }

type attempts struct {
	failures []time.Time
	locked   time.Time // until
	last     time.Time
}

// limiter counts failures by username only: behind a proxy, client addresses
// can be forged. All names are treated alike, whether they exist or not, and an
// entry is dropped only once it holds neither a recent failure nor a lock, so
// trying other names changes nothing.
type limiter struct {
	names map[string]*attempts
	max   int
	swept time.Time
}

func newLimiter() *limiter { return &limiter{names: make(map[string]*attempts), max: maxTracked} }

// check refuses a locked name, and an untracked one while no more can be
// tracked.
func (l *limiter) check(name string, now time.Time) error {
	l.sweep(now)
	a := l.names[name]
	switch {
	case a == nil && len(l.names) >= l.max:
		return &RateLimitError{RetryAfter: sweepEvery}
	case a != nil && now.Before(a.locked):
		return &RateLimitError{RetryAfter: a.locked.Sub(now)}
	}
	return nil
}

// sweep drops the entries that no longer matter, now and then.
func (l *limiter) sweep(now time.Time) {
	if now.Sub(l.swept) < sweepEvery {
		return
	}
	l.swept = now
	for name, a := range l.names {
		if now.Sub(a.last) >= FailureWindow && !now.Before(a.locked) {
			delete(l.names, name)
		}
	}
}

func (l *limiter) fail(name string, now time.Time) {
	a := l.names[name]
	if a == nil {
		a = &attempts{}
		l.names[name] = a
	}
	recent := a.failures[:0]
	for _, t := range a.failures {
		if now.Sub(t) < FailureWindow {
			recent = append(recent, t)
		}
	}
	a.failures, a.last = append(recent, now), now
	if len(a.failures) >= MaxFailures {
		a.locked, a.failures = now.Add(Lockout), nil
	}
}

// checkTurn waits for the right to check a password. Checks are slow on a small
// computer, so only one runs and few wait.
func (s *Service) checkTurn() (done func(), err error) {
	select {
	case s.queue <- struct{}{}:
	default:
		return nil, &RateLimitError{RetryAfter: busyRetry}
	}
	s.checking <- struct{}{}
	return func() {
		<-s.checking
		<-s.queue
	}, nil
}

// matches compares a password with a hash. It requires a turn.
func matches(hash []byte, password string) (bool, error) {
	err := bcrypt.CompareHashAndPassword(hash, []byte(password))
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, bcrypt.ErrMismatchedHashAndPassword), errors.Is(err, bcrypt.ErrPasswordTooLong):
		return false, nil
	}
	return false, fmt.Errorf("verify password: %w", err)
}

// Login verifies the password and creates a session. It returns
// ErrInvalidCredentials or a *RateLimitError on refusal.
func (s *Service) Login(username, password string) (string, Session, error) {
	name := normalize(username)
	name = name[:min(len(name), maxKey)]

	turn, err := s.checkTurn()
	if err != nil {
		return "", Session{}, err
	}
	// Given up before writing, which others need not wait for.
	done := sync.OnceFunc(turn)
	defer done()
	if err := s.limits.check(name, s.clock()); err != nil {
		return "", Session{}, err
	}
	s.mu.Lock()
	u, known := s.users[name]
	s.mu.Unlock()
	hash := s.dummyHash
	if known {
		hash = []byte(u.Hash)
	}
	ok, err := matches(hash, password)
	if err != nil {
		return "", Session{}, err
	}
	if !ok || !known || u.Disabled {
		s.limits.fail(name, s.clock())
		return "", Session{}, ErrInvalidCredentials
	}
	done()

	s.write.Lock()
	defer s.write.Unlock()
	now := s.clock().UTC()
	err = s.change(func(users map[string]user) error {
		// The account may have changed while the password was checked.
		current, still := users[name]
		if !still || current.Disabled || current.Epoch != u.Epoch {
			return ErrInvalidCredentials
		}
		current.LastLogin = &now
		users[name] = current
		return nil
	}, nil)
	switch {
	case errors.Is(err, ErrInvalidCredentials):
		return "", Session{}, err
	case err != nil:
		// Only the time of this login is lost; refusing it would lock everybody
		// out of a full disk.
		s.log.Error("last login not stored", "error", err)
		s.mu.Lock()
		current, still := s.users[name]
		s.mu.Unlock()
		if !still || current.Disabled || current.Epoch != u.Epoch {
			return "", Session{}, ErrInvalidCredentials
		}
	}
	return s.startSession(name)
}
