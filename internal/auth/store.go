package auth

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math/big"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"golang.org/x/crypto/bcrypt"
)

const (
	// Username is the account that exists from the start and that a password
	// reset restores.
	Username = "admin"
	// RoleAdmin can also control the decoder and manage users.
	RoleAdmin = "admin"
	// RoleViewer sees everything and changes only its own password.
	RoleViewer = "viewer"

	// CredentialsFile is the single account of earlier versions. It is imported
	// once and never written.
	CredentialsFile = "auth.json"
	// UsersFile holds the accounts.
	UsersFile = "users.json"
	// SessionsFile holds hashes of the session tokens.
	SessionsFile = "sessions.json"
	// PasswordFile holds the generated plain-text password of Username.
	PasswordFile = "initial-password.txt"
	// lockFile serializes the server and a password reset.
	lockFile = "users.lock"

	fileVersion = 1

	passwordLength   = 20
	passwordAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789"
)

type user struct {
	Username   string     `json:"username"`
	Role       string     `json:"role"`
	Hash       string     `json:"hash"`
	MustChange bool       `json:"must_change_password"`
	Disabled   bool       `json:"disabled"`
	Created    time.Time  `json:"created"`
	LastLogin  *time.Time `json:"last_login,omitempty"`
	// Epoch changes whenever the user's sessions must end.
	Epoch string `json:"epoch"`
}

type usersDocument struct {
	Version int    `json:"version"`
	Users   []user `json:"users"`
}

type storedSession struct {
	TokenHash string    `json:"token_sha256"`
	Username  string    `json:"username"`
	Expires   time.Time `json:"expires"`
	Epoch     string    `json:"epoch"`
}

type sessionsDocument struct {
	Version  int             `json:"version"`
	Sessions []storedSession `json:"sessions"`
}

func tokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func parseUsers(data []byte) (map[string]user, error) {
	var doc usersDocument
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&doc); err != nil {
		return nil, fmt.Errorf("parse %s: %w", UsersFile, err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%s: more than one document", UsersFile)
	}
	if doc.Version != fileVersion {
		return nil, fmt.Errorf("%s: unsupported version %d", UsersFile, doc.Version)
	}
	users := make(map[string]user, len(doc.Users))
	for i, u := range doc.Users {
		_, seen := users[u.Username]
		_, herr := bcrypt.Cost([]byte(u.Hash))
		if seen || !validUsername(u.Username) || !validRole(u.Role) || u.Epoch == "" || herr != nil {
			return nil, fmt.Errorf("%s: invalid or repeated user at position %d", UsersFile, i+1)
		}
		users[u.Username] = u
	}
	return users, nil
}

// importCredentials reads the account of an earlier version.
func importCredentials(dataDir string, now time.Time) (map[string]user, error) {
	var c struct {
		Username string `json:"username"`
		Role     string `json:"role"`
		Hash     string `json:"hash"`
	}
	data, err := os.ReadFile(filepath.Join(dataDir, CredentialsFile))
	if err != nil {
		return nil, fmt.Errorf("read credentials: %w", err)
	}
	if err := json.Unmarshal(data, &c); err != nil {
		return nil, fmt.Errorf("parse %s: %w", CredentialsFile, err)
	}
	if !validUsername(c.Username) || !validRole(c.Role) {
		return nil, fmt.Errorf("%s: missing or invalid username or role", CredentialsFile)
	}
	if _, err := bcrypt.Cost([]byte(c.Hash)); err != nil {
		return nil, fmt.Errorf("%s: invalid password hash: %w", CredentialsFile, err)
	}
	epoch, err := newEpoch()
	if err != nil {
		return nil, err
	}
	return map[string]user{c.Username: {
		Username: c.Username, Role: c.Role, Hash: c.Hash, Created: now.UTC(), Epoch: epoch,
	}}, nil
}

func unmarshalVersion(data []byte, doc *sessionsDocument) error {
	if err := json.Unmarshal(data, doc); err != nil {
		return fmt.Errorf("parse %s: %w", SessionsFile, err)
	}
	if doc.Version != fileVersion {
		return fmt.Errorf("%s: unsupported version %d", SessionsFile, doc.Version)
	}
	return nil
}

func prepareDataDir(dataDir string) error {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return fmt.Errorf("create data dir: %w", err)
	}
	if err := os.Chmod(dataDir, 0o700); err != nil {
		return fmt.Errorf("restrict data dir: %w", err)
	}
	return nil
}

// withFileLock runs fn while no other process changes the accounts.
func withFileLock(dataDir string, fn func() error) (err error) {
	f, err := os.OpenFile(filepath.Join(dataDir, lockFile), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return fmt.Errorf("open lock: %w", err)
	}
	// Closing releases the lock.
	defer func() { err = errors.Join(err, f.Close()) }()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		return fmt.Errorf("lock accounts: %w", err)
	}
	return fn()
}

func randomString(alphabet string, length int) (string, error) {
	out := make([]byte, length)
	size := big.NewInt(int64(len(alphabet)))
	for i := range out {
		n, err := rand.Int(rand.Reader, size)
		if err != nil {
			return "", fmt.Errorf("generate random string: %w", err)
		}
		out[i] = alphabet[n.Int64()]
	}
	return string(out), nil
}

func generatePassword() (string, error) { return randomString(passwordAlphabet, passwordLength) }

func newEpoch() (string, error) { return randomString(passwordAlphabet, 16) }

func writeJSONFile(path string, doc any) ([]byte, error) {
	data, err := json.Marshal(doc)
	if err != nil {
		return nil, fmt.Errorf("encode %s: %w", filepath.Base(path), err)
	}
	return data, writePrivate(path, data)
}

// readIfPresent returns nil data for a missing file.
func readIfPresent(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", filepath.Base(path), err)
	}
	return data, nil
}

// writePrivate atomically replaces path with a 0600 file.
func writePrivate(path string, data []byte) (err error) {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return fmt.Errorf("create %s: %w", path, err)
	}
	defer func() {
		if err != nil {
			if rerr := os.Remove(tmp.Name()); rerr != nil && !errors.Is(rerr, os.ErrNotExist) {
				err = errors.Join(err, rerr)
			}
		}
	}()
	_, werr := tmp.Write(data)
	if err := errors.Join(werr, tmp.Chmod(0o600), tmp.Sync(), tmp.Close()); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("replace %s: %w", path, err)
	}
	return nil
}
