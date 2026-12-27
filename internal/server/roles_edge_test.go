package server_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/coder/websocket"

	"adsb-explorer/internal/auth"
	"adsb-explorer/internal/server"
)

type access int

const (
	public  access = iota // no session
	session               // also while the password must be changed
	member                // any user with a chosen password
	admin
)

// Every route the server registers, with who may use it. A new route has to be
// added here.
var routes = map[string]access{
	"GET /healthz": public, "GET /login": public, "GET /{$}": public, "POST /api/login": public,
	"POST /api/logout": session, "POST /api/password": session, "GET /api/me": session,
	"GET /api/snapshot": member, "GET /api/trails": member, "GET /api/lookup/{hex}": member,
	"GET /api/history": member, "GET /api/flights": member, "GET /api/flights/{id}": member,
	"GET /api/airspace": member, "GET /api/replay": member, "GET /api/replay/activity": member, "GET /api/replay/days": member, "GET /api/weather": member, "GET /api/online": member,
	"GET /api/online/trails": member, "GET /ws": member, "GET /ws/raw": member,
	"GET /api/users": admin, "POST /api/users": admin, "PATCH /api/users/{username}": admin,
	"POST /api/users/{username}/password": admin, "DELETE /api/users/{username}": admin,
	"POST /api/decoder": admin,
}

func TestEveryRegisteredRouteIsListed(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || len(call.Args) != 2 {
				return true
			}
			fun, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || (fun.Sel.Name != "Handle" && fun.Sel.Name != "HandleFunc") {
				return true
			}
			lit, ok := call.Args[0].(*ast.BasicLit)
			if !ok {
				return true // the files of the UI, which are public
			}
			pattern, err := strconv.Unquote(lit.Value)
			if err != nil {
				t.Fatal(err)
			}
			found[pattern] = true
			if _, listed := routes[pattern]; !listed {
				t.Errorf("%s: route %q is not in the access table", name, pattern)
			}
			return true
		})
	}
	for pattern := range routes {
		if !found[pattern] {
			t.Errorf("route %q is not registered", pattern)
		}
	}
}

func TestEveryRouteByEveryCaller(t *testing.T) {
	e := newEnv(t, func(o *server.Options) { o.Raw = rawStub{full: true} })
	adminToken := e.session(t).Value
	cookie := func(token string) *http.Cookie { return &http.Cookie{Name: server.CookieName, Value: token} }
	signIn := func(name, password string) string {
		token, _, err := e.auth.Login(name, password)
		if err != nil {
			t.Fatal(err)
		}
		return token
	}
	add := func(name, role string, chosen bool) (string, string) {
		_, password, err := e.auth.CreateUser(e.admin(), name, role)
		if err != nil {
			t.Fatal(err)
		}
		token := signIn(name, password)
		if chosen {
			if err := e.auth.ChangePassword(token, password, "a longer password"); err != nil {
				t.Fatal(err)
			}
			password = "a longer password"
		}
		return password, token
	}
	viewerPassword, _ := add("viewer", auth.RoleViewer, true)
	freshPassword, _ := add("fresh", auth.RoleViewer, false)
	freshAdminPassword, _ := add("freshadmin", auth.RoleAdmin, false)
	_, disabled := add("disabled", auth.RoleAdmin, true)
	_, deleted := add("deleted", auth.RoleAdmin, true)
	demotedPassword, demoted := add("demoted", auth.RoleAdmin, true)
	yes, viewerRole := true, auth.RoleViewer
	if _, err := e.auth.UpdateUser(e.admin(), "disabled", nil, &yes); err != nil {
		t.Fatal(err)
	}
	if err := e.auth.DeleteUser(e.admin(), "deleted"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.auth.UpdateUser(e.admin(), "demoted", &viewerRole, nil); err != nil {
		t.Fatal(err)
	}

	callers := []struct {
		name  string
		token func() string
		level access
		gated bool
	}{
		{"nobody", func() string { return "" }, public, false},
		{"forged", func() string { return "forged" }, public, false},
		{"disabled", func() string { return disabled }, public, false},
		{"deleted", func() string { return deleted }, public, false},
		{"demoted, old session", func() string { return demoted }, public, false},
		{"viewer", func() string { return signIn("viewer", viewerPassword) }, member, false},
		{"demoted, new session", func() string { return signIn("demoted", demotedPassword) }, member, false},
		{"must change", func() string { return signIn("fresh", freshPassword) }, session, true},
		{"admin who must change", func() string { return signIn("freshadmin", freshAdminPassword) }, session, true},
	}
	for pattern, need := range routes {
		method, path, _ := strings.Cut(pattern, " ")
		path = strings.NewReplacer("{$}", "", "{hex}", "abc123", "{id}", "1", "{username}", "viewer").Replace(path)
		if need == public {
			continue
		}
		methods := []string{method}
		if method == "GET" {
			methods = append(methods, "HEAD")
		}
		for _, method := range methods {
			for _, caller := range callers {
				token := caller.token()
				var c *http.Cookie
				if token != "" {
					c = cookie(token)
				}
				w := e.do(method, path, `{"role":"admin"}`, c)
				refused := ""
				switch {
				case caller.level == public:
					refused = "401 unauthorized"
				case caller.gated && need >= member:
					refused = "403 password change required"
				case need == admin && caller.level < admin:
					refused = "403 forbidden"
				}
				body := w.Body.String()
				if refused != "" {
					code, message, _ := strings.Cut(refused, " ")
					if strconv.Itoa(w.Code) != code || body != `{"error":"`+message+`"}` {
						t.Errorf("%s %s by %s: %d %s, want %s", method, path, caller.name, w.Code, body, refused)
					}
				} else if w.Code == http.StatusUnauthorized || strings.Contains(body, "password change required") || body == `{"error":"forbidden"}` {
					t.Errorf("%s %s by %s: %d %s", method, path, caller.name, w.Code, body)
				}
			}
		}
	}
	if _, ok := e.auth.Session(adminToken); !ok {
		t.Error("the admin was signed out")
	}
}

func TestOpenSocketsEndWithEveryRevocation(t *testing.T) {
	yes, adminRole := true, auth.RoleAdmin
	revocations := map[string]func(e *env, other string) error{
		"disable": func(e *env, _ string) error { _, err := e.auth.UpdateUser(e.admin(), "anna", nil, &yes); return err },
		"role": func(e *env, _ string) error {
			_, err := e.auth.UpdateUser(e.admin(), "anna", &adminRole, nil)
			return err
		},
		"reset":  func(e *env, _ string) error { _, _, err := e.auth.ResetUser(e.admin(), "anna"); return err },
		"delete": func(e *env, _ string) error { return e.auth.DeleteUser(e.admin(), "anna") },
		"own password change elsewhere": func(e *env, other string) error {
			return e.auth.ChangePassword(other, "a longer password", "another long password")
		},
	}
	for name, revoke := range revocations {
		for _, path := range []string{"/ws", "/ws/raw"} {
			t.Run(name+path, func(t *testing.T) {
				// Only the session's end signal and the check can close these.
				e := newEnv(t, func(o *server.Options) { o.Raw = rawStub{batches: make(chan []byte)} })
				e.session(t)
				_, password, err := e.auth.CreateUser(e.admin(), "anna", auth.RoleViewer)
				if err != nil {
					t.Fatal(err)
				}
				watcher, _, err := e.auth.Login("anna", password)
				if err != nil {
					t.Fatal(err)
				}
				if err := e.auth.ChangePassword(watcher, password, "a longer password"); err != nil {
					t.Fatal(err)
				}
				other, _, err := e.auth.Login("anna", "a longer password")
				if err != nil {
					t.Fatal(err)
				}
				ts := listen(t, e)
				conn, _, err := websocket.Dial(testContext(t), ts.URL+path, &websocket.DialOptions{
					HTTPHeader: http.Header{"Cookie": {(&http.Cookie{Name: server.CookieName, Value: watcher}).String()}},
				})
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = conn.CloseNow() })
				if err := revoke(e, other); err != nil {
					t.Fatal(err)
				}
				for {
					if _, _, err := conn.Read(testContext(t)); err != nil {
						if websocket.CloseStatus(err) != websocket.StatusPolicyViolation {
							t.Errorf("closed with %v", err)
						}
						return
					}
				}
			})
		}
	}
}

// Unknown, disabled and wrong password look the same, and the list and errors
// carry no secrets.
func TestAccountAnswersGiveNothingAway(t *testing.T) {
	e := newEnv(t)
	adminCookie := e.session(t)
	_, password, err := e.auth.CreateUser(e.admin(), "anna", auth.RoleViewer)
	if err != nil {
		t.Fatal(err)
	}
	yes := true
	if _, err := e.auth.UpdateUser(e.admin(), "anna", nil, &yes); err != nil {
		t.Fatal(err)
	}
	var answers []string
	for _, body := range []string{
		`{"username":"anna","password":"` + password + `"}`,
		`{"username":"anna","password":"wrong"}`,
		`{"username":"nobody","password":"wrong"}`,
		`{"username":"admin","password":"wrong"}`,
		`{"username":"admin","password":"` + strings.Repeat("x", 500) + `"}`,
		`{"username":"` + strings.Repeat("x", 500) + `","password":"wrong"}`,
	} {
		w := e.do("POST", "/api/login", body, nil)
		answers = append(answers, strconv.Itoa(w.Code)+w.Body.String()+w.Header().Get("Set-Cookie"))
	}
	if slices.Sort(answers); len(slices.Compact(answers)) != 1 {
		t.Errorf("answers differ: %v", answers)
	}
	list := e.do("GET", "/api/users", "", adminCookie).Body.String()
	for _, secret := range []string{"$2a$", "hash", "epoch", "token", password, e.password, adminCookie.Value} {
		if strings.Contains(list, secret) {
			t.Errorf("user list contains %q: %s", secret, list)
		}
	}
}
