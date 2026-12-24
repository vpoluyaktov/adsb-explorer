package auth

import (
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"
)

const (
	// MaxUsers bounds the number of accounts.
	MaxUsers = 50

	minPasswordCharacters = 10
	maxPasswordBytes      = 72
)

// Refusals of account changes. Their texts are part of the API.
var (
	ErrNoSession       = errors.New("unauthorized")
	ErrForbidden       = errors.New("forbidden")
	ErrOwnAccount      = errors.New("not on your own account")
	ErrNoSuchUser      = errors.New("no such user")
	ErrInvalidUsername = errors.New("invalid username")
	ErrInvalidRole     = errors.New("invalid role")
	ErrUsernameTaken   = errors.New("username taken")
	ErrTooManyUsers    = errors.New("too many users")
	ErrWrongPassword   = errors.New("wrong password")
	ErrPasswordShort   = errors.New("password too short")
	ErrPasswordLong    = errors.New("password too long")
	ErrPasswordSame    = errors.New("password unchanged")
	ErrPasswordName    = errors.New("password is the username")
)

var usernamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{1,31}$`)

func validUsername(name string) bool { return usernamePattern.MatchString(name) }

func validRole(role string) bool { return role == RoleAdmin || role == RoleViewer }

// User describes an account without its secrets.
type User struct {
	Username   string     `json:"username"`
	Role       string     `json:"role"`
	Disabled   bool       `json:"disabled"`
	MustChange bool       `json:"must_change_password"`
	Created    time.Time  `json:"created"`
	LastLogin  *time.Time `json:"last_login,omitempty"`
	Sessions   int        `json:"sessions"`
}

// describe requires s.mu.
func (s *Service) describe(u user) User {
	out := User{
		Username: u.Username, Role: u.Role, Disabled: u.Disabled, MustChange: u.MustChange,
		Created: u.Created, LastLogin: u.LastLogin,
	}
	now := s.clock()
	for _, sess := range s.sessions {
		if sess.username == u.Username && sess.epoch == u.Epoch && now.Before(sess.expires) {
			out.Sessions++
		}
	}
	return out
}

func (s *Service) user(name string) User {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.describe(s.users[name])
}

// Users lists the accounts by name.
func (s *Service) Users() []User {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]User, 0, len(s.users))
	for _, name := range slices.Sorted(maps.Keys(s.users)) {
		out = append(out, s.describe(s.users[name]))
	}
	return out
}

// administer applies a change on behalf of actor. Its session and role are
// checked again under the lock, after what a password reset stored is taken
// over: a revoked session changes nothing, and two admins cannot demote each
// other.
func (s *Service) administer(actor Session, action, target string, edit func(users map[string]user) error) error {
	err := s.change(func(users map[string]user) error {
		s.mu.Lock()
		current, ok := s.lookup(actor.key)
		s.mu.Unlock()
		switch {
		case !ok:
			return ErrNoSession
		case current.Role != RoleAdmin || current.MustChangePassword:
			return ErrForbidden
		}
		return edit(users)
	}, nil)
	if err == nil {
		s.log.Info("user changed", "by", actor.Username, "action", action, "user", target)
	}
	return err
}

// oneTime makes a one-time password.
func (s *Service) oneTime() (password, hash, epoch string, err error) {
	if password, err = generatePassword(); err != nil {
		return "", "", "", err
	}
	h, err := bcrypt.GenerateFromPassword([]byte(password), s.cost)
	if err != nil {
		return "", "", "", fmt.Errorf("hash password: %w", err)
	}
	epoch, err = newEpoch()
	return password, string(h), epoch, err
}

// CreateUser adds an account and returns its one-time password.
func (s *Service) CreateUser(actor Session, username, role string) (User, string, error) {
	name := normalize(username)
	if !validUsername(name) {
		return User{}, "", ErrInvalidUsername
	}
	if !validRole(role) {
		return User{}, "", ErrInvalidRole
	}
	password, hash, epoch, err := s.oneTime()
	if err != nil {
		return User{}, "", err
	}
	s.write.Lock()
	defer s.write.Unlock()
	err = s.administer(actor, "create "+role, name, func(users map[string]user) error {
		if _, taken := users[name]; taken {
			return ErrUsernameTaken
		}
		if len(users) >= MaxUsers {
			return ErrTooManyUsers
		}
		users[name] = user{
			Username: name, Role: role, Hash: hash, Epoch: epoch, MustChange: true, Created: s.clock().UTC(),
		}
		return nil
	})
	if err != nil {
		return User{}, "", err
	}
	return s.user(name), password, nil
}

// target prepares a change of an existing account other than the actor's.
func target(users map[string]user, actor, name string) (user, error) {
	if name == actor {
		return user{}, ErrOwnAccount
	}
	u, ok := users[name]
	if !ok {
		return user{}, ErrNoSuchUser
	}
	return u, nil
}

// UpdateUser changes the role, the disabled state or both; nil leaves a value.
func (s *Service) UpdateUser(actor Session, username string, role *string, disabled *bool) (User, error) {
	if role != nil && !validRole(*role) {
		return User{}, ErrInvalidRole
	}
	name := normalize(username)
	epoch, err := newEpoch()
	if err != nil {
		return User{}, err
	}
	var action []string
	if role != nil {
		action = append(action, "role "+*role)
	}
	if disabled != nil {
		action = append(action, fmt.Sprintf("disabled %t", *disabled))
	}
	s.write.Lock()
	defer s.write.Unlock()
	err = s.administer(actor, strings.Join(action, ", "), name, func(users map[string]user) error {
		u, err := target(users, actor.Username, name)
		if err != nil {
			return err
		}
		next := u
		if role != nil {
			next.Role = *role
		}
		if disabled != nil {
			next.Disabled = *disabled
		}
		if next.Role != u.Role || next.Disabled != u.Disabled {
			next.Epoch = epoch
		}
		users[name] = next
		return nil
	})
	if err != nil {
		return User{}, err
	}
	return s.user(name), nil
}

// ResetUser replaces the password of another account with a one-time password.
func (s *Service) ResetUser(actor Session, username string) (User, string, error) {
	name := normalize(username)
	password, hash, epoch, err := s.oneTime()
	if err != nil {
		return User{}, "", err
	}
	s.write.Lock()
	defer s.write.Unlock()
	err = s.administer(actor, "new password", name, func(users map[string]user) error {
		u, err := target(users, actor.Username, name)
		if err != nil {
			return err
		}
		u.Hash, u.Epoch, u.MustChange = hash, epoch, true
		users[name] = u
		return nil
	})
	if err != nil {
		return User{}, "", err
	}
	return s.user(name), password, nil
}

// DeleteUser removes another account.
func (s *Service) DeleteUser(actor Session, username string) error {
	name := normalize(username)
	s.write.Lock()
	defer s.write.Unlock()
	return s.administer(actor, "delete", name, func(users map[string]user) error {
		if _, err := target(users, actor.Username, name); err != nil {
			return err
		}
		delete(users, name)
		return nil
	})
}

// ChangePassword changes the password of the session's user. That session
// stays; the user's others end.
func (s *Service) ChangePassword(token, current, next string) error {
	key := tokenHash(token)
	sess, ok := s.Session(token)
	if !ok {
		return ErrNoSession
	}
	name := sess.Username
	switch {
	case utf8.RuneCountInString(next) < minPasswordCharacters:
		return ErrPasswordShort
	case len(next) > maxPasswordBytes:
		return ErrPasswordLong
	case next == current:
		return ErrPasswordSame
	case strings.EqualFold(next, name):
		return ErrPasswordName
	}

	done, err := s.checkTurn()
	if err != nil {
		return err
	}
	defer done()
	if err := s.limits.check(name, s.clock()); err != nil {
		return err
	}
	s.mu.Lock()
	u := s.users[name]
	s.mu.Unlock()
	ok, err = matches([]byte(u.Hash), current)
	if err != nil {
		return err
	}
	if !ok {
		s.limits.fail(name, s.clock())
		return ErrWrongPassword
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(next), s.cost)
	if err != nil {
		return fmt.Errorf("hash password: %w", err)
	}
	epoch, err := newEpoch()
	if err != nil {
		return err
	}

	s.write.Lock()
	defer s.write.Unlock()
	if _, ok := s.Session(token); !ok {
		return ErrNoSession
	}
	err = s.change(func(users map[string]user) error {
		now, still := users[name]
		if !still || now.Epoch != u.Epoch {
			return ErrNoSession
		}
		now.Hash, now.Epoch, now.MustChange = string(hash), epoch, false
		users[name] = now
		return nil
	}, func() {
		if own, ok := s.sessions[key]; ok {
			own.epoch = epoch
			s.sessions[key] = own
		}
	})
	if err != nil {
		return err
	}
	// The kept session has the new epoch.
	s.saveSessions()
	s.log.Info("password changed", "user", name)
	return nil
}
