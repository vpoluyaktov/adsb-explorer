// Package auth manages the accounts, sessions and login rate limiting.
//
// Accounts and sessions are kept in memory and written through to files. Two
// locks guard them: write is held while something changes, including the slow
// disk writes; mu only while memory is read or swapped, so that looking up a
// session, which happens on every request, never waits for the disk. bcrypt
// runs outside both.
//
// A password reset runs in a second process. Every change therefore locks the
// accounts file and reads it again first, so the server never writes its older
// state over the reset.
package auth

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
)

const (
	// SessionTTL is the lifetime of a session.
	SessionTTL = 7 * 24 * time.Hour
	// MaxSessions is the number of sessions per user; the oldest ends.
	MaxSessions = 10
)

// Session is an authenticated session.
type Session struct {
	Username string
	Role     string
	// MustChangePassword is set while the password is a one-time password.
	MustChangePassword bool
	Expires            time.Time
	// Done is closed when the session ends.
	Done <-chan struct{}
	// key identifies the session, to check it again when it acts.
	key string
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
	username string
	epoch    string
	expires  time.Time
	done     chan struct{}
}

// Service authenticates users.
type Service struct {
	dir   string
	clock func() time.Time
	log   *slog.Logger
	cost  int
	// dummyHash is compared for unknown users, so that they take as long.
	dummyHash []byte

	// queue admits one password check and those waiting for it; checking is
	// held by the running one.
	queue    chan struct{}
	checking chan struct{}
	limits   *limiter // used while holding checking

	write sync.Mutex
	raw   []byte // the accounts file as last read or written

	mu       sync.Mutex
	users    map[string]user
	sessions map[string]session // by token hash
}

// New loads the accounts from dataDir. Without any it imports the account of an
// earlier version or else generates one.
func New(dataDir string, opts Options) (*Service, error) {
	opts = opts.withDefaults()
	if err := prepareDataDir(dataDir); err != nil {
		return nil, err
	}
	dummy, err := bcrypt.GenerateFromPassword([]byte("no such user"), opts.BcryptCost)
	if err != nil {
		return nil, fmt.Errorf("hash password: %w", err)
	}
	s := &Service{
		dir: dataDir, clock: opts.Clock, log: opts.Logger, cost: opts.BcryptCost, dummyHash: dummy,
		queue: make(chan struct{}, 1+maxWaiting), checking: make(chan struct{}, 1), limits: newLimiter(),
		sessions: make(map[string]session),
	}
	if err := withFileLock(dataDir, s.load); err != nil {
		return nil, err
	}
	s.loadSessions()
	return s, nil
}

// load requires the file lock.
func (s *Service) load() error {
	data, err := readIfPresent(filepath.Join(s.dir, UsersFile))
	if err != nil {
		return err
	}
	if data != nil {
		s.users, err = parseUsers(data)
		s.raw = data
		return err
	}
	users, err := importCredentials(s.dir, s.clock())
	if errors.Is(err, fs.ErrNotExist) {
		users = make(map[string]user)
		if err := s.setAdminPassword(users); err != nil {
			return err
		}
		s.log.Info("generated admin password", "file", filepath.Join(s.dir, PasswordFile))
	} else if err != nil {
		return err
	}
	s.raw, err = writeUsers(s.dir, users)
	s.users = users
	return err
}

func writeUsers(dir string, users map[string]user) ([]byte, error) {
	doc := usersDocument{Version: fileVersion, Users: []user{}}
	for _, name := range slices.Sorted(maps.Keys(users)) {
		doc.Users = append(doc.Users, users[name])
	}
	return writeJSONFile(filepath.Join(dir, UsersFile), doc)
}

// setAdminPassword gives Username a new password, written to PasswordFile, and
// makes it an enabled admin.
func (s *Service) setAdminPassword(users map[string]user) error {
	password, err := generatePassword()
	if err != nil {
		return err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), s.cost)
	if err != nil {
		return fmt.Errorf("hash password: %w", err)
	}
	epoch, err := newEpoch()
	if err != nil {
		return err
	}
	u, ok := users[Username]
	if !ok {
		u = user{Username: Username, Created: s.clock().UTC()}
	}
	u.Role, u.Hash, u.Epoch, u.Disabled, u.MustChange = RoleAdmin, string(hash), epoch, false, false
	users[Username] = u
	// The password file goes first: a stored hash must never lack its password.
	return writePrivate(filepath.Join(s.dir, PasswordFile), []byte(password+"\n"))
}

// ResetPassword gives the admin account a new password and returns the file
// containing it. A running server applies it at its next change or restart and
// never undoes it.
func ResetPassword(dataDir string, opts Options) (string, error) {
	opts = opts.withDefaults()
	if err := prepareDataDir(dataDir); err != nil {
		return "", err
	}
	s := &Service{dir: dataDir, clock: opts.Clock, log: opts.Logger, cost: opts.BcryptCost}
	err := withFileLock(dataDir, func() error {
		data, err := readIfPresent(filepath.Join(dataDir, UsersFile))
		if err != nil {
			return err
		}
		var users map[string]user
		if data != nil {
			if users, err = parseUsers(data); err != nil {
				return err
			}
		} else if users, err = importCredentials(dataDir, opts.Clock()); err != nil {
			// A reset is also the way out of a damaged old account file.
			opts.Logger.Warn("starting without the earlier account", "error", err)
			users = make(map[string]user)
		}
		if err := s.setAdminPassword(users); err != nil {
			return err
		}
		_, err = writeUsers(dataDir, users)
		return err
	})
	if err != nil {
		return "", err
	}
	return filepath.Join(dataDir, PasswordFile), nil
}

// change applies edit to the accounts and stores the result. Nothing changes if
// edit or the write fails. Sessions that the change revokes end; keep, if given,
// runs first, with s.mu held, to move sessions to a new epoch. What another
// process stored is taken over first, whatever becomes of the edit. It requires
// s.write.
func (s *Service) change(edit func(users map[string]user) error, keep func()) error {
	return withFileLock(s.dir, func() error {
		disk, err := readIfPresent(filepath.Join(s.dir, UsersFile))
		if err != nil {
			return err
		}
		if disk != nil && !bytes.Equal(disk, s.raw) {
			users, err := parseUsers(disk)
			if err != nil {
				return err
			}
			s.apply(users, disk, nil)
		}
		// Only the holder of s.write writes s.users, so reading needs no s.mu.
		next := maps.Clone(s.users)
		if err := edit(next); err != nil {
			return err
		}
		data, err := writeUsers(s.dir, next)
		if err != nil {
			return err
		}
		s.apply(next, data, keep)
		return nil
	})
}

// apply makes stored accounts the current ones. It requires s.write.
func (s *Service) apply(users map[string]user, data []byte, keep func()) {
	s.raw = data
	s.mu.Lock()
	s.users = users
	if keep != nil {
		keep()
	}
	ended := false
	for key, sess := range s.sessions {
		if u, ok := users[sess.username]; !ok || u.Disabled || u.Epoch != sess.epoch {
			s.remove(key)
			ended = true
		}
	}
	s.mu.Unlock()
	if ended {
		// The new epoch already keeps them out after a restart.
		s.saveSessions()
	}
}

// Session returns the live session for token.
func (s *Service) Session(token string) (Session, bool) {
	key := tokenHash(token)
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lookup(key)
}

// lookup requires s.mu.
func (s *Service) lookup(key string) (Session, bool) {
	sess, ok := s.sessions[key]
	if !ok {
		return Session{}, false
	}
	u, ok := s.users[sess.username]
	if !ok || u.Disabled || u.Epoch != sess.epoch || !s.clock().Before(sess.expires) {
		s.remove(key)
		return Session{}, false
	}
	return Session{
		Username: u.Username, Role: u.Role, MustChangePassword: u.MustChange,
		Expires: sess.expires, Done: sess.done, key: key,
	}, true
}

// Logout ends the session for token, if any.
func (s *Service) Logout(token string) {
	key := tokenHash(token)
	s.mu.Lock()
	sess, ok := s.sessions[key]
	s.remove(key)
	s.mu.Unlock()
	if !ok {
		return
	}
	s.write.Lock()
	defer s.write.Unlock()
	if !s.saveSessions() {
		s.distrustStored(sess.username)
	}
}

// distrustStored gives a user a new epoch, so that the sessions file, which
// could not be updated, cannot bring back a revoked session. The sessions that
// remain stay valid until a restart. It requires s.write.
func (s *Service) distrustStored(username string) {
	var previous string
	epoch, err := newEpoch()
	if err == nil {
		err = s.change(func(users map[string]user) error {
			if u, ok := users[username]; ok {
				previous, u.Epoch = u.Epoch, epoch
				users[username] = u
			}
			return nil
		}, func() {
			for key, sess := range s.sessions {
				if sess.username == username && sess.epoch == previous {
					sess.epoch = epoch
					s.sessions[key] = sess
				}
			}
		})
	}
	if err != nil {
		s.log.Error("a logged out session may return after a restart", "user", username, "error", err)
	}
}

// remove requires s.mu.
func (s *Service) remove(key string) {
	if sess, ok := s.sessions[key]; ok {
		close(sess.done)
		delete(s.sessions, key)
	}
}

// startSession adds a session and ends those over the limit. It requires
// s.write and reports the token.
func (s *Service) startSession(username string) (string, Session, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", Session{}, fmt.Errorf("generate session token: %w", err)
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	key, now := tokenHash(token), s.clock()

	s.mu.Lock()
	var own []string
	for k, old := range s.sessions {
		switch {
		case !now.Before(old.expires):
			s.remove(k)
		case old.username == username:
			own = append(own, k)
		}
	}
	slices.SortFunc(own, func(a, b string) int { return s.sessions[a].expires.Compare(s.sessions[b].expires) })
	evicted := false
	for len(own) >= MaxSessions {
		s.remove(own[0])
		own, evicted = own[1:], true
	}
	s.sessions[key] = session{username: username, epoch: s.users[username].Epoch, expires: now.Add(SessionTTL), done: make(chan struct{})}
	sess, _ := s.lookup(key)
	s.mu.Unlock()

	if !s.saveSessions() && evicted {
		s.distrustStored(username)
	}
	return token, sess, nil
}

// saveSessions writes the sessions and reports success. It requires s.write.
func (s *Service) saveSessions() bool {
	s.mu.Lock()
	doc := sessionsDocument{Version: fileVersion, Sessions: []storedSession{}}
	for _, key := range slices.Sorted(maps.Keys(s.sessions)) {
		sess := s.sessions[key]
		doc.Sessions = append(doc.Sessions, storedSession{
			TokenHash: key, Username: sess.username, Expires: sess.expires.UTC(), Epoch: sess.epoch,
		})
	}
	s.mu.Unlock()
	if _, err := writeJSONFile(filepath.Join(s.dir, SessionsFile), doc); err != nil {
		s.log.Error("sessions not stored; they will not survive a restart", "error", err)
		return false
	}
	return true
}

// loadSessions restores the sessions that are still valid. Without a readable
// file everybody signs in again.
func (s *Service) loadSessions() {
	data, err := readIfPresent(filepath.Join(s.dir, SessionsFile))
	var doc sessionsDocument
	if err == nil && data != nil {
		err = unmarshalVersion(data, &doc)
	}
	if err != nil {
		s.log.Warn("starting without sessions", "error", err)
		return
	}
	now := s.clock()
	for _, stored := range doc.Sessions {
		u, ok := s.users[stored.Username]
		if ok && !u.Disabled && u.Epoch == stored.Epoch && now.Before(stored.Expires) {
			s.sessions[stored.TokenHash] = session{
				username: u.Username, epoch: u.Epoch, expires: stored.Expires, done: make(chan struct{}),
			}
		}
	}
}

// normalize makes a typed username comparable.
func normalize(username string) string { return strings.ToLower(strings.TrimSpace(username)) }
