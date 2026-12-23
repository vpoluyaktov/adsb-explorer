package auth_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"adsb-explorer/internal/auth"
)

type clock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *clock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

func options(c *clock) auth.Options {
	return auth.Options{Clock: c.Now, BcryptCost: bcrypt.MinCost, Logger: slog.New(slog.DiscardHandler)}
}

func readPassword(t *testing.T, dir string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "initial-password.txt"))
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(b))
}

func newService(t *testing.T) (*auth.Service, *clock, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "data")
	c := &clock{now: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	s, err := auth.New(dir, options(c))
	if err != nil {
		t.Fatal(err)
	}
	return s, c, readPassword(t, dir)
}

func assertMode(t *testing.T, path string, want os.FileMode) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != want {
		t.Errorf("%s mode = %o, want %o", filepath.Base(path), got, want)
	}
}

func TestFirstRun(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	var logs bytes.Buffer
	opts := auth.Options{BcryptCost: bcrypt.MinCost, Logger: slog.New(slog.NewTextHandler(&logs, nil))}
	if _, err := auth.New(dir, opts); err != nil {
		t.Fatal(err)
	}
	assertMode(t, dir, 0o700)
	assertMode(t, filepath.Join(dir, "auth.json"), 0o600)
	assertMode(t, filepath.Join(dir, "initial-password.txt"), 0o600)

	password := readPassword(t, dir)
	if len(password) != 20 {
		t.Errorf("password length = %d, want 20", len(password))
	}
	if strings.Contains(logs.String(), password) {
		t.Error("password was logged")
	}
	if !strings.Contains(logs.String(), filepath.Join(dir, "initial-password.txt")) {
		t.Errorf("password file path not logged: %s", &logs)
	}

	data, err := os.ReadFile(filepath.Join(dir, "auth.json"))
	if err != nil {
		t.Fatal(err)
	}
	var stored map[string]string
	if err := json.Unmarshal(data, &stored); err != nil {
		t.Fatal(err)
	}
	if stored["username"] != "admin" || stored["role"] != "admin" || bytes.Contains(data, []byte(password)) {
		t.Errorf("auth.json has wrong user or contains the password")
	}
	if err := bcrypt.CompareHashAndPassword([]byte(stored["hash"]), []byte(password)); err != nil {
		t.Errorf("hash does not match: %v", err)
	}

	// A second start keeps the account.
	if _, err := auth.New(dir, opts); err != nil {
		t.Fatal(err)
	}
	if readPassword(t, dir) != password {
		t.Error("password regenerated on restart")
	}
}

func TestExistingDataDirIsRestricted(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := auth.New(dir, options(&clock{})); err != nil {
		t.Fatal(err)
	}
	assertMode(t, dir, 0o700)
}

func TestCorruptCredentialsAreNotReplaced(t *testing.T) {
	for _, content := range []string{"", "{", "{}", `{"username":"admin","role":"admin","hash":"x"}`} {
		dir := t.TempDir()
		path := filepath.Join(dir, "auth.json")
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := auth.New(dir, options(&clock{})); err == nil {
			t.Errorf("%q: want error", content)
		}
		if got, err := os.ReadFile(path); err != nil || string(got) != content {
			t.Errorf("%q: file changed (%v)", content, err)
		}
	}
}

func TestResetPassword(t *testing.T) {
	dir := t.TempDir()
	c := &clock{}
	if _, err := auth.New(dir, options(c)); err != nil {
		t.Fatal(err)
	}
	old := readPassword(t, dir)
	// Permissions are restored even if someone loosened them.
	if err := os.Chmod(filepath.Join(dir, "initial-password.txt"), 0o644); err != nil {
		t.Fatal(err)
	}
	path, err := auth.ResetPassword(dir, options(c))
	if err != nil {
		t.Fatal(err)
	}
	if path != filepath.Join(dir, "initial-password.txt") {
		t.Errorf("path = %s", path)
	}
	assertMode(t, path, 0o600)
	s, err := auth.New(dir, options(c))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Login("admin", old); !errors.Is(err, auth.ErrInvalidCredentials) {
		t.Errorf("old password: %v", err)
	}
	if _, _, err := s.Login("admin", readPassword(t, dir)); err != nil {
		t.Errorf("new password: %v", err)
	}
}

func TestLogin(t *testing.T) {
	s, c, password := newService(t)
	for name, cred := range map[string][2]string{
		"wrong password": {"admin", "nope"},
		"wrong user":     {"root", password},
		"user case":      {"Admin", password},
		"over 72 bytes":  {"admin", strings.Repeat("x", 100)},
	} {
		if _, _, err := s.Login(cred[0], cred[1]); !errors.Is(err, auth.ErrInvalidCredentials) {
			t.Errorf("%s: %v", name, err)
		}
		c.Advance(auth.FailureWindow)
	}
	token, sess, err := s.Login("admin", password)
	if err != nil {
		t.Fatal(err)
	}
	// 32 random bytes in unpadded base64.
	if len(token) != 43 || sess.Username != "admin" || sess.Role != "admin" {
		t.Errorf("token length %d, session %+v", len(token), sess)
	}
	other, _, err := s.Login("admin", password)
	if err != nil || other == token {
		t.Errorf("tokens must differ: %v", err)
	}
	if _, ok := s.Session(""); ok {
		t.Error("empty token accepted")
	}
}

func fail(t *testing.T, s *auth.Service, n int) {
	t.Helper()
	for i := range n {
		if _, _, err := s.Login("admin", "wrong"); !errors.Is(err, auth.ErrInvalidCredentials) {
			t.Fatalf("attempt %d: %v", i+1, err)
		}
	}
}

func retryAfter(t *testing.T, err error) time.Duration {
	t.Helper()
	var limited *auth.RateLimitError
	if !errors.As(err, &limited) {
		t.Fatalf("err = %v, want RateLimitError", err)
	}
	return limited.RetryAfter
}

func TestRateLimit(t *testing.T) {
	s, c, password := newService(t)
	fail(t, s, 4)
	if _, _, err := s.Login("admin", password); err != nil {
		t.Fatalf("after 4 failures: %v", err)
	}
	fail(t, s, 1)

	_, _, err := s.Login("admin", password)
	if got := retryAfter(t, err); got != 15*time.Minute {
		t.Errorf("RetryAfter = %v", got)
	}
	// Attempts while locked out must not extend the lockout.
	c.Advance(15*time.Minute - time.Second)
	_, _, err = s.Login("admin", "wrong")
	if got := retryAfter(t, err); got != time.Second {
		t.Errorf("RetryAfter = %v", got)
	}
	c.Advance(time.Second)
	if _, _, err := s.Login("admin", password); err != nil {
		t.Errorf("after lockout: %v", err)
	}
}

func TestRateLimitWindowSlides(t *testing.T) {
	s, c, password := newService(t)
	for range 20 {
		fail(t, s, 1)
		c.Advance(4 * time.Minute) // at most 4 failures in any 15 minutes
	}
	if _, _, err := s.Login("admin", password); err != nil {
		t.Errorf("spread out failures locked the account: %v", err)
	}
}

func TestRateLimitUnderConcurrency(t *testing.T) {
	s, _, _ := newService(t)
	var wg sync.WaitGroup
	results := make(chan error, 50)
	for range 50 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _, err := s.Login("admin", "wrong")
			results <- err
		}()
	}
	wg.Wait()
	close(results)
	checked := 0
	for err := range results {
		if errors.Is(err, auth.ErrInvalidCredentials) {
			checked++
		}
	}
	if checked != auth.MaxFailures {
		t.Errorf("%d guesses were checked, want %d", checked, auth.MaxFailures)
	}
}

func isClosed(ch <-chan struct{}) bool {
	select {
	case <-ch:
		return true
	default:
		return false
	}
}

func TestSessionExpiryAndLogout(t *testing.T) {
	s, c, password := newService(t)
	first, a, err := s.Login("admin", password)
	if err != nil {
		t.Fatal(err)
	}
	second, b, err := s.Login("admin", password)
	if err != nil {
		t.Fatal(err)
	}

	s.Logout(second)
	s.Logout(second)
	s.Logout("unknown")
	if _, ok := s.Session(second); ok || !isClosed(b.Done) {
		t.Error("logout did not end the session")
	}
	if _, ok := s.Session(first); !ok || isClosed(a.Done) {
		t.Error("logout ended another session")
	}

	c.Advance(7*24*time.Hour - time.Second)
	if _, ok := s.Session(first); !ok {
		t.Error("expired early")
	}
	c.Advance(time.Second)
	if _, ok := s.Session(first); ok || !isClosed(a.Done) {
		t.Error("session must expire after 7 days")
	}
}
