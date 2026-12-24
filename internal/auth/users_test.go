package auth_test

import (
	"bytes"
	"errors"
	"fmt"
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

// Written by the single-user version of this package; the password is random
// and used nowhere else.
const (
	oldAuthJSON = `{"username":"admin","role":"admin","hash":"$2a$10$ASa.2CcBVNIYVOqwwhpnPO5ZywQB4/QCQDXDISfkjXX.62vD4ilVS"}`
	oldPassword = "hoj6cAqArJo6TMa6aGen"
)

const chosen = "correct horse battery"

func read(t *testing.T, dir, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func restart(t *testing.T, dir string, c *clock) *auth.Service {
	t.Helper()
	s, err := auth.New(dir, options(c))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func login(t *testing.T, s *auth.Service, name, password string) string {
	t.Helper()
	token, _, err := s.Login(name, password)
	if err != nil {
		t.Fatalf("login %s: %v", name, err)
	}
	return token
}

func create(t *testing.T, s *auth.Service, name, role string) string {
	t.Helper()
	_, password, err := s.CreateUser(s.As("admin"), name, role)
	if err != nil {
		t.Fatal(err)
	}
	return password
}

func live(s *auth.Service, token string) bool {
	_, ok := s.Session(token)
	return ok
}

// readOnly makes writes into dir fail until the returned function is called.
func readOnly(t *testing.T, dir string) func() {
	t.Helper()
	if os.Getuid() == 0 {
		t.Skip("root writes anywhere")
	}
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	restore := func() {
		if err := os.Chmod(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(restore)
	return restore
}

func TestImportOfTheEarlierAccount(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "auth.json"), []byte(oldAuthJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	c := &clock{}
	s := restart(t, dir, c)
	_, sess, err := s.Login(" Admin ", oldPassword)
	if err != nil || sess.MustChangePassword || sess.Role != auth.RoleAdmin {
		t.Fatalf("%+v %v", sess, err)
	}
	if got := read(t, dir, "auth.json"); string(got) != oldAuthJSON {
		t.Errorf("auth.json changed: %s", got)
	}
	assertMode(t, filepath.Join(dir, "users.json"), 0o600)
	if _, err := os.Stat(filepath.Join(dir, "initial-password.txt")); !os.IsNotExist(err) {
		t.Errorf("a password was generated: %v", err)
	}
}

func TestInvalidUsersFileStopsTheStart(t *testing.T) {
	for _, content := range []string{
		"", "{", `{"version":2,"users":[]}`,
		`{"version":1,"users":[{"username":"anna","role":"boss","hash":"x","epoch":"e"}]}`,
	} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "users.json"), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := auth.New(dir, options(&clock{})); err == nil {
			t.Errorf("%q: started", content)
		}
		if _, err := auth.ResetPassword(dir, options(&clock{})); err == nil {
			t.Errorf("%q: reset", content)
		}
		if got := read(t, dir, "users.json"); string(got) != content {
			t.Errorf("%q: overwritten", content)
		}
	}
}

func TestSessionsSurviveARestart(t *testing.T) {
	s, c, password := newService(t)
	dir := s.Dir()
	token := login(t, s, "admin", password)
	gone := login(t, s, "admin", password)
	s.Logout(gone)
	if data := read(t, dir, "sessions.json"); bytes.Contains(data, []byte(token)) {
		t.Error("the token is stored")
	}
	assertMode(t, filepath.Join(dir, "sessions.json"), 0o600)

	s = restart(t, dir, c)
	if !live(s, token) || live(s, gone) {
		t.Errorf("kept %v, logged out %v", live(s, token), live(s, gone))
	}
	if err := os.WriteFile(filepath.Join(dir, "sessions.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if live(restart(t, dir, c), token) {
		t.Error("session from a damaged file")
	}
}

func TestLogoutThatCannotBeStored(t *testing.T) {
	s, c, password := newService(t)
	dir := s.Dir()
	kept := login(t, s, "admin", password)
	gone := login(t, s, "admin", password)
	// Only the sessions file cannot be replaced.
	path := filepath.Join(dir, "sessions.json")
	stored := read(t, dir, "sessions.json")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(path, "in the way"), 0o700); err != nil {
		t.Fatal(err)
	}
	s.Logout(gone)
	if live(s, gone) || !live(s, kept) {
		t.Fatal("wrong session ended")
	}
	if err := os.RemoveAll(path); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, stored, 0o600); err != nil {
		t.Fatal(err)
	}
	if live(restart(t, dir, c), gone) {
		t.Error("the logged out session came back")
	}
}

func TestFailedWriteChangesNothing(t *testing.T) {
	s, _, password := newService(t)
	annas := create(t, s, "anna", auth.RoleViewer)
	admin := login(t, s, "admin", password)
	anna := login(t, s, "anna", annas)
	before := read(t, s.Dir(), "users.json")
	restore := readOnly(t, s.Dir())

	disabled, role := true, auth.RoleAdmin
	if _, _, err := s.CreateUser(s.As("admin"), "ben", auth.RoleViewer); err == nil {
		t.Error("created")
	}
	if _, err := s.UpdateUser(s.As("admin"), "anna", &role, &disabled); err == nil {
		t.Error("updated")
	}
	if _, _, err := s.ResetUser(s.As("admin"), "anna"); err == nil {
		t.Error("reset")
	}
	if err := s.DeleteUser(s.As("admin"), "anna"); err == nil {
		t.Error("deleted")
	}
	if err := s.ChangePassword(anna, annas, chosen); err == nil {
		t.Error("password changed")
	}
	users := s.Users()
	if len(users) != 2 || users[1].Role != auth.RoleViewer || users[1].Disabled || !live(s, anna) || !live(s, admin) {
		t.Errorf("memory changed: %+v", users)
	}
	// Signing in still works; only its time is lost.
	login(t, s, "anna", annas)
	restore()
	if got := read(t, s.Dir(), "users.json"); string(got) != string(before) && !strings.Contains(string(got), "last_login") {
		t.Error("file changed")
	}
}

func TestResetWhileTheServerRuns(t *testing.T) {
	s, c, password := newService(t)
	dir := s.Dir()
	create(t, s, "anna", auth.RoleViewer)
	old := login(t, s, "admin", password)
	if _, err := auth.ResetPassword(dir, options(c)); err != nil {
		t.Fatal(err)
	}
	fresh := readPassword(t, dir)
	// The running server must not write its older state over the reset.
	if _, _, err := s.Login("admin", password); !errors.Is(err, auth.ErrInvalidCredentials) {
		t.Errorf("old password: %v", err)
	}
	if live(s, old) {
		t.Error("the old admin session survived the next write")
	}
	login(t, s, "admin", fresh)
	s = restart(t, dir, c)
	login(t, s, "admin", fresh)
	if _, _, err := s.Login("admin", password); err == nil || len(s.Users()) != 2 || live(s, old) {
		t.Error("the reset was undone")
	}
}

func TestPasswordsAndSessionsOfOtherUsers(t *testing.T) {
	s, _, password := newService(t)
	admin := login(t, s, "admin", password)
	first := create(t, s, "Anna", auth.RoleViewer)
	one := login(t, s, "anna", first)
	two := login(t, s, "ANNA ", first)
	if sess, _ := s.Session(one); !sess.MustChangePassword {
		t.Error("one-time password need not be changed")
	}
	for next, want := range map[string]error{
		"short":                 auth.ErrPasswordShort,
		strings.Repeat("x", 73): auth.ErrPasswordLong,
		first:                   auth.ErrPasswordSame,
	} {
		if err := s.ChangePassword(one, first, next); !errors.Is(err, want) {
			t.Errorf("%q: %v", next, err)
		}
	}
	if err := s.ChangePassword(one, "not the password", chosen); !errors.Is(err, auth.ErrWrongPassword) {
		t.Errorf("wrong current: %v", err)
	}
	if err := s.ChangePassword(one, first, chosen); err != nil {
		t.Fatal(err)
	}
	if sess, ok := s.Session(one); !ok || sess.MustChangePassword {
		t.Error("own session ended or still restricted")
	}
	if live(s, two) || !live(s, admin) {
		t.Error("the user's other session must end, other users' must not")
	}
	if !live(restart(t, s.Dir(), &clock{now: s.Now()}), one) {
		t.Error("own session lost in the restart")
	}

	disabled, enabled := true, false
	if _, err := s.UpdateUser(s.As("admin"), "anna", nil, &disabled); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Login("anna", chosen); !errors.Is(err, auth.ErrInvalidCredentials) || live(s, one) {
		t.Errorf("disabled: %v", err)
	}
	if _, err := s.UpdateUser(s.As("admin"), "anna", nil, &enabled); err != nil {
		t.Fatal(err)
	}
	current := chosen
	for _, step := range []struct {
		name string
		end  func() error
	}{
		{"role", func() error {
			role := auth.RoleAdmin
			_, err := s.UpdateUser(s.As("admin"), "anna", &role, nil)
			return err
		}},
		{"new password", func() error {
			_, password, err := s.ResetUser(s.As("admin"), "anna")
			current = password
			return err
		}},
		{"delete", func() error { return s.DeleteUser(s.As("admin"), "anna") }},
	} {
		token := login(t, s, "anna", current)
		if err := step.end(); err != nil {
			t.Fatal(err)
		}
		if live(s, token) {
			t.Errorf("%s did not end the session", step.name)
		}
	}
}

func TestAccountRules(t *testing.T) {
	s, _, _ := newService(t)
	for _, name := range []string{"a", "-anna", "an na", strings.Repeat("a", 33), "änna"} {
		if _, _, err := s.CreateUser(s.As("admin"), name, auth.RoleViewer); !errors.Is(err, auth.ErrInvalidUsername) {
			t.Errorf("%q: %v", name, err)
		}
	}
	create(t, s, "anna", auth.RoleAdmin)
	disabled := true
	_, update := s.UpdateUser(s.As("admin"), "admin", nil, &disabled)
	_, _, reset := s.ResetUser(s.As("admin"), "ADMIN")
	_, _, taken := s.CreateUser(s.As("admin"), "anna", auth.RoleViewer)
	_, _, role := s.CreateUser(s.As("admin"), "ben", "owner")
	for _, c := range []struct{ got, want error }{
		{update, auth.ErrOwnAccount}, {reset, auth.ErrOwnAccount}, {s.DeleteUser(s.As("admin"), "admin"), auth.ErrOwnAccount},
		{taken, auth.ErrUsernameTaken}, {role, auth.ErrInvalidRole}, {s.DeleteUser(s.As("admin"), "nobody"), auth.ErrNoSuchUser},
	} {
		if !errors.Is(c.got, c.want) {
			t.Errorf("%v, want %v", c.got, c.want)
		}
	}
	for i := len(s.Users()); i < auth.MaxUsers; i++ {
		create(t, s, fmt.Sprintf("user%d", i), auth.RoleViewer)
	}
	if _, _, err := s.CreateUser(s.As("admin"), "onemore", auth.RoleViewer); !errors.Is(err, auth.ErrTooManyUsers) {
		t.Errorf("limit: %v", err)
	}
}

func TestAdminsCannotRemoveEachOther(t *testing.T) {
	for range 20 {
		s, _, _ := newService(t)
		first := create(t, s, "anna", auth.RoleAdmin)
		if err := s.ChangePassword(login(t, s, "anna", first), first, chosen); err != nil {
			t.Fatal(err)
		}
		viewer := auth.RoleViewer
		sessions := map[string]auth.Session{"admin": s.As("admin"), "anna": s.As("anna")}
		var wg sync.WaitGroup
		for actor, other := range map[string]string{"admin": "anna", "anna": "admin"} {
			wg.Go(func() {
				if _, err := s.UpdateUser(sessions[actor], other, &viewer, nil); err != nil && !errors.Is(err, auth.ErrForbidden) && !errors.Is(err, auth.ErrNoSession) {
					t.Error(err)
				}
			})
		}
		wg.Wait()
		admins := 0
		for _, u := range s.Users() {
			if u.Role == auth.RoleAdmin {
				admins++
			}
		}
		if admins != 1 {
			t.Fatalf("%d admins", admins)
		}
	}
}

func TestSessionLimit(t *testing.T) {
	s, c, password := newService(t)
	var tokens []string
	for range auth.MaxSessions + 1 {
		tokens = append(tokens, login(t, s, "admin", password))
		c.Advance(1)
	}
	if live(s, tokens[0]) || !live(s, tokens[1]) || s.Users()[0].Sessions != auth.MaxSessions {
		t.Errorf("%+v", s.Users())
	}
}

func TestLockoutIsPerUsername(t *testing.T) {
	s, _, password := newService(t)
	annas := create(t, s, "anna", auth.RoleViewer)
	for _, name := range []string{"anna", "nobody"} {
		for range auth.MaxFailures {
			if _, _, err := s.Login(name, "wrong"); !errors.Is(err, auth.ErrInvalidCredentials) {
				t.Fatal(err)
			}
		}
		var limited *auth.RateLimitError
		if _, _, err := s.Login(strings.ToUpper(name), annas); !errors.As(err, &limited) {
			t.Errorf("%s: %v", name, err)
		}
	}
	login(t, s, "admin", password)
}

func TestFewPasswordChecksMayWait(t *testing.T) {
	s, err := auth.New(t.TempDir(), auth.Options{BcryptCost: bcrypt.DefaultCost, Logger: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	busy := 0
	for i := range 30 {
		wg.Go(func() {
			_, _, err := s.Login(fmt.Sprintf("user%d", i), "wrong")
			var limited *auth.RateLimitError
			if errors.As(err, &limited) && limited.RetryAfter.Seconds() == 5 {
				mu.Lock()
				busy++
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	if busy == 0 || busy > 19 {
		t.Errorf("%d of 30 refused", busy)
	}
}

func TestConcurrentUse(t *testing.T) {
	s, _, password := newService(t)
	annas := create(t, s, "anna", auth.RoleViewer)
	admin := login(t, s, "admin", password)
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			for j := range 5 {
				if token, _, err := s.Login("anna", annas); err == nil {
					live(s, token)
					s.Logout(token)
				}
				live(s, admin)
				s.Users()
				disabled := j%2 == 1
				if _, err := s.UpdateUser(s.As("admin"), "anna", nil, &disabled); err != nil {
					t.Error(err)
				}
				if _, _, err := s.CreateUser(s.As("admin"), fmt.Sprintf("u%d-%d", i, j), auth.RoleViewer); err != nil {
					t.Error(err)
				}
			}
		})
	}
	wg.Wait()
	if len(s.Users()) != 42 || !live(s, admin) {
		t.Errorf("%d users", len(s.Users()))
	}
}

// Also a request that was admitted before another admin ended its session.
func TestRequestInFlightAfterRevocation(t *testing.T) {
	s, _, _ := newService(t)
	first := create(t, s, "anna", auth.RoleAdmin)
	token := login(t, s, "anna", first)
	if err := s.ChangePassword(token, first, chosen); err != nil {
		t.Fatal(err)
	}
	admitted, _ := s.Session(token)
	if _, _, err := s.ResetUser(s.As("admin"), "anna"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.CreateUser(admitted, "intruder", auth.RoleAdmin); !errors.Is(err, auth.ErrNoSession) {
		t.Errorf("%v", err)
	}
}

// Failures on other names drop neither the count nor the lock of an account.
func TestOtherNamesCannotFlushAnAccount(t *testing.T) {
	s, c, password := newService(t)
	annas := create(t, s, "anna", auth.RoleViewer)
	wrong := func(name string) {
		t.Helper()
		c.Advance(time.Millisecond)
		var limited *auth.RateLimitError
		if _, _, err := s.Login(name, "wrong"); !errors.Is(err, auth.ErrInvalidCredentials) && !errors.As(err, &limited) {
			t.Fatal(err)
		}
	}
	// 5000 failures: many names once, some often enough to lock.
	flood := func() {
		for i := range 5000 {
			wrong(fmt.Sprintf("other%d", i%1000+i/4000*1000))
		}
	}
	for range auth.MaxFailures - 1 {
		wrong("admin")
	}
	flood()
	wrong("admin")
	var limited *auth.RateLimitError
	if _, _, err := s.Login("admin", password); !errors.As(err, &limited) {
		t.Errorf("the count of failures was dropped: %v", err)
	}

	for range auth.MaxFailures {
		wrong("anna")
	}
	for i := range 5000 {
		wrong(fmt.Sprintf("name%d", i%1000))
	}
	if _, _, err := s.Login("anna", annas); !errors.As(err, &limited) {
		t.Errorf("the lock was dropped: %v", err)
	}
}

func TestFullLimiterRefusesNewNamesUntilEntriesExpire(t *testing.T) {
	s, c, password := newService(t)
	s.Track(3)
	for _, name := range []string{"one", "two", "three"} {
		if _, _, err := s.Login(name, "wrong"); !errors.Is(err, auth.ErrInvalidCredentials) {
			t.Fatal(err)
		}
	}
	var limited *auth.RateLimitError
	for _, name := range []string{"admin", "nobody"} {
		if _, _, err := s.Login(name, password); !errors.As(err, &limited) {
			t.Errorf("%s while full: %v", name, err)
		}
	}
	// A tracked name is still checked and counted.
	if _, _, err := s.Login("one", "wrong"); !errors.Is(err, auth.ErrInvalidCredentials) {
		t.Errorf("tracked name: %v", err)
	}
	c.Advance(auth.FailureWindow)
	login(t, s, "admin", password)
}
