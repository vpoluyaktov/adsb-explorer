package auth_test

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"adsb-explorer/internal/auth"
)

func isLimited(err error) bool {
	var limited *auth.RateLimitError
	return errors.As(err, &limited)
}

// Trying many other names must not be a way to lift the lock of an account.
func TestLockSurvivesManyOtherNames(t *testing.T) {
	s, c, password := newService(t)
	fail(t, s, auth.MaxFailures)
	if _, _, err := s.Login("admin", password); !isLimited(err) {
		t.Fatalf("not locked: %v", err)
	}
	for i := range 1000 {
		c.Advance(1)
		if _, _, err := s.Login(fmt.Sprintf("nobody%d", i), "wrong"); !errors.Is(err, auth.ErrInvalidCredentials) {
			t.Fatal(err)
		}
	}
	if _, _, err := s.Login("admin", password); !isLimited(err) {
		t.Errorf("1000 other names lifted the lock: %v", err)
	}
}

func TestLockIgnoresCaseAndSpacesAndSparesSessions(t *testing.T) {
	s, _, password := newService(t)
	other := create(t, s, "anna", auth.RoleViewer)
	open := login(t, s, "admin", password)
	for _, name := range []string{"Admin", " admin", "ADMIN ", "\tadmin\n", "aDmIn"} {
		if _, _, err := s.Login(name, "wrong"); !errors.Is(err, auth.ErrInvalidCredentials) {
			t.Fatalf("%q: %v", name, err)
		}
	}
	if _, _, err := s.Login("admin", password); !isLimited(err) {
		t.Errorf("spelling dodged the lock: %v", err)
	}
	if !live(s, open) {
		t.Error("the lock ended a session")
	}
	if err := s.ChangePassword(open, password, chosen); !isLimited(err) {
		t.Errorf("password change while locked: %v", err)
	}
	login(t, s, "anna", other)
}

// A reset by the second process revokes the admin's sessions. The first change
// that makes the running server notice must not be carried out for one of them.
func TestRevokedAdminCannotChangeUsers(t *testing.T) {
	s, c, password := newService(t)
	old := login(t, s, "admin", password)
	if _, err := auth.ResetPassword(s.Dir(), options(c)); err != nil {
		t.Fatal(err)
	}
	// The server calls CreateUser only after checking the session, as here.
	sess, ok := s.Session(old)
	if !ok {
		return // noticed at once: nothing left to misuse
	}
	_, _, err := s.CreateUser(sess, "intruder", auth.RoleAdmin)
	if err == nil {
		t.Errorf("a session revoked by the reset created an admin (session live afterwards: %v)", live(s, old))
	}
}

func TestDamagedUsersFilesStopTheStartAndStay(t *testing.T) {
	s, c, _ := newService(t)
	good := read(t, s.Dir(), auth.UsersFile)
	cases := map[string][]byte{
		"empty":          {},
		"half":           good[:len(good)/2],
		"future":         bytes.Replace(good, []byte(`"version":1`), []byte(`"version":2`), 1),
		"mixed case":     bytes.Replace(good, []byte(`"username":"admin"`), []byte(`"username":"Admin"`), 1),
		"unknown field":  bytes.Replace(good, []byte(`"version":1`), []byte(`"version":1,"x":1`), 1),
		"written twice":  append(append([]byte{}, good...), good...),
		"trailing text":  append(append([]byte{}, good...), "garbage"...),
		"repeated admin": bytes.Replace(good, []byte(`"users":[`), append([]byte(`"users":[`), append(good[bytes.Index(good, []byte(`[{`))+1:len(good)-2], ',')...), 1),
	}
	for name, data := range cases {
		dir := t.TempDir()
		path := filepath.Join(dir, auth.UsersFile)
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := auth.New(dir, options(c)); err == nil {
			t.Errorf("%s: started", name)
		} else if strings.Contains(err.Error(), "$2a$") {
			t.Errorf("%s: hash in error %v", name, err)
		}
		if got := read(t, dir, auth.UsersFile); !bytes.Equal(got, data) {
			t.Errorf("%s: file was changed", name)
		}
	}
}

func TestRevocationsHoldAfterRestart(t *testing.T) {
	s, c, password := newService(t)
	dir := s.Dir()
	admin := login(t, s, "admin", password)
	var gone []string
	person := func(name string) string {
		pw := create(t, s, name, auth.RoleViewer)
		token := login(t, s, name, pw)
		gone = append(gone, token)
		return pw
	}
	person("deleted")
	person("disabled")
	person("reset")
	person("out")
	yes, no := true, false
	if err := s.DeleteUser(s.As("admin"), "deleted"); err != nil {
		t.Fatal(err)
	}
	create(t, s, "deleted", auth.RoleViewer) // the same name again
	for _, state := range []*bool{&yes, &no} {
		if _, err := s.UpdateUser(s.As("admin"), "disabled", nil, state); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := s.ResetUser(s.As("admin"), "reset"); err != nil {
		t.Fatal(err)
	}
	s.Logout(gone[3])

	for _, when := range []string{"before", "after"} {
		for i, token := range gone {
			if live(s, token) {
				t.Errorf("%s restart: revoked session %d is live", when, i)
			}
		}
		if !live(s, admin) {
			t.Errorf("%s restart: the admin was signed out", when)
		}
		s = restart(t, dir, c)
	}
	c.Advance(auth.SessionTTL)
	if s = restart(t, dir, c); live(s, admin) {
		t.Error("an expired session came back")
	}
}

func TestEleventhSessionStaysEndedAfterRestart(t *testing.T) {
	s, c, password := newService(t)
	var tokens []string
	for range auth.MaxSessions + 1 {
		c.Advance(1)
		tokens = append(tokens, login(t, s, "admin", password))
	}
	s = restart(t, s.Dir(), c)
	for i, token := range tokens {
		if live(s, token) != (i > 0) {
			t.Errorf("session %d: live=%v", i, live(s, token))
		}
	}
}

func TestSecretsStayOutOfLogsAndFiles(t *testing.T) {
	var log bytes.Buffer
	_, c, _ := newService(t)
	dir := t.TempDir()
	opts := options(c)
	opts.Logger = slog.New(slog.NewTextHandler(&log, &slog.HandlerOptions{Level: slog.LevelDebug}))
	s, err := auth.New(dir, opts)
	if err != nil {
		t.Fatal(err)
	}
	initial := readPassword(t, dir)
	admin := login(t, s, "admin", initial)
	one := create(t, s, "anna", auth.RoleViewer)
	token := login(t, s, "anna", one)
	if err := s.ChangePassword(token, one, chosen); err != nil {
		t.Fatal(err)
	}
	_, two, err := s.ResetUser(s.As("admin"), "anna")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Login("anna", "a mistyped secret"); err == nil {
		t.Fatal("wrong password accepted")
	}
	secrets := []string{initial, one, two, chosen, "a mistyped secret", admin, token, "$2a$"}
	for _, secret := range secrets {
		if strings.Contains(log.String(), secret) {
			t.Errorf("log contains %q", secret)
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.Name() == auth.PasswordFile {
			continue
		}
		data := read(t, dir, entry.Name())
		for _, secret := range secrets[:7] {
			if bytes.Contains(data, []byte(secret)) {
				t.Errorf("%s contains a secret", entry.Name())
			}
		}
		info, err := entry.Info()
		if err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("%s: mode %v %v", entry.Name(), info.Mode(), err)
		}
	}
}

// Going back to the previous version needs auth.json exactly as it was.
func TestEarlierAccountFileSurvivesEverything(t *testing.T) {
	_, c, _ := newService(t)
	dir := t.TempDir()
	path := filepath.Join(dir, auth.CredentialsFile)
	if err := os.WriteFile(path, []byte(oldAuthJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	s := restart(t, dir, c)
	token := login(t, s, "admin", oldPassword)
	if err := s.ChangePassword(token, oldPassword, chosen); err != nil {
		t.Fatal(err)
	}
	create(t, s, "anna", auth.RoleAdmin)
	if _, err := auth.ResetPassword(dir, options(c)); err != nil {
		t.Fatal(err)
	}
	if got := read(t, dir, auth.CredentialsFile); string(got) != oldAuthJSON {
		t.Errorf("auth.json changed: %s", got)
	}
}

// Unknown names must answer like accounts, also after many other names.
func TestFlushingDoesNotRevealAccounts(t *testing.T) {
	s, c, _ := newService(t)
	create(t, s, "anna", auth.RoleViewer)
	answer := map[string]bool{}
	for _, name := range []string{"anna", "nobody"} {
		for range auth.MaxFailures {
			_, _, _ = s.Login(name, "wrong")
		}
	}
	for i := range 1000 {
		c.Advance(1)
		_, _, _ = s.Login(fmt.Sprintf("other%d", i), "wrong")
	}
	for _, name := range []string{"anna", "nobody"} {
		_, _, err := s.Login(name, "wrong")
		answer[name] = isLimited(err)
	}
	if answer["anna"] != answer["nobody"] {
		t.Errorf("locked after 1000 other names: account %v, unknown name %v", answer["anna"], answer["nobody"])
	}
}
