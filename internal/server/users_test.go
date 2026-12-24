package server_test

import (
	"encoding/json"
	"net/http"
	"sync"
	"testing"

	"github.com/coder/websocket"

	"adsb-explorer/internal/auth"
	"adsb-explorer/internal/server"
)

func TestRolesAndPasswordChange(t *testing.T) {
	e := newEnv(t)
	admin := e.session(t)
	expect := func(name, method, path, body string, cookie *http.Cookie, code int, want string) []byte {
		t.Helper()
		w := e.do(method, path, body, cookie)
		if w.Code != code || want != "" && w.Body.String() != want {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
		return w.Body.Bytes()
	}

	var created struct {
		Password string `json:"password"`
		User     struct {
			Username   string `json:"username"`
			MustChange bool   `json:"must_change_password"`
		} `json:"user"`
	}
	data := expect("create", "POST", "/api/users", `{"username":"Anna","role":"viewer"}`, admin, 201, "")
	if err := json.Unmarshal(data, &created); err != nil || created.User.Username != "anna" || !created.User.MustChange || len(created.Password) != 20 {
		t.Fatalf("%s %v", data, err)
	}
	w := e.do("POST", "/api/login", `{"username":"anna","password":"`+created.Password+`"}`, nil)
	if w.Code != 200 || w.Body.String() != `{"username":"anna","role":"viewer","must_change_password":true}` {
		t.Fatalf("login: %d %s", w.Code, w.Body)
	}
	anna := w.Result().Cookies()[0]

	required := `{"error":"password change required"}`
	for _, path := range []string{"/api/snapshot", "/api/trails", "/api/history", "/api/flights", "/api/airspace", "/api/users", "/api/lookup/abc123", "/ws", "/ws/raw"} {
		expect("gated "+path, "GET", path, "", anna, 403, required)
	}
	expect("gated decoder", "POST", "/api/decoder", `{"action":"stop"}`, anna, 403, required)
	expect("me", "GET", "/api/me", "", anna, 200, "")
	expect("short", "POST", "/api/password", `{"current":"`+created.Password+`","new":"short"}`, anna, 400, `{"error":"password too short"}`)
	expect("wrong", "POST", "/api/password", `{"current":"nope","new":"a longer password"}`, anna, 403, `{"error":"wrong password"}`)
	expect("change", "POST", "/api/password", `{"current":"`+created.Password+`","new":"a longer password"}`, anna, 204, "")
	expect("after change", "GET", "/api/snapshot", "", anna, 200, "")

	forbidden := `{"error":"forbidden"}`
	for _, route := range [][2]string{
		{"GET", "/api/users"}, {"POST", "/api/users"}, {"PATCH", "/api/users/admin"},
		{"POST", "/api/users/admin/password"}, {"DELETE", "/api/users/admin"}, {"POST", "/api/decoder"},
	} {
		expect("viewer "+route[0]+route[1], route[0], route[1], `{}`, anna, 403, forbidden)
		expect("anonymous "+route[0]+route[1], route[0], route[1], `{}`, nil, 401, "")
	}

	expect("self", "DELETE", "/api/users/admin", "", admin, 409, `{"error":"not on your own account"}`)
	expect("unknown", "DELETE", "/api/users/ben", "", admin, 404, `{"error":"no such user"}`)
	expect("empty change", "PATCH", "/api/users/anna", `{}`, admin, 400, `{"error":"invalid request"}`)
	expect("not json", "POST", "/api/users/anna/password", "", admin, 400, `{"error":"invalid request"}`)
	expect("taken", "POST", "/api/users", `{"username":"anna","role":"viewer"}`, admin, 409, `{"error":"username taken"}`)

	ts := listen(t, e)
	conn, _, err := websocket.Dial(testContext(t), ts.URL+"/ws", &websocket.DialOptions{
		HTTPHeader: http.Header{"Cookie": {(&http.Cookie{Name: server.CookieName, Value: anna.Value}).String()}},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.CloseNow() })
	expect("disable", "PATCH", "/api/users/anna", `{"disabled":true}`, admin, 200, "")
	for {
		if _, _, err := conn.Read(testContext(t)); err != nil {
			if websocket.CloseStatus(err) != websocket.StatusPolicyViolation {
				t.Errorf("socket: %v", err)
			}
			break
		}
	}
	expect("disabled", "GET", "/api/me", "", anna, 401, "")
}

var actors sync.Map // *env to the admin's auth.Session

// admin is a live session of the admin, to act on the accounts directly.
func (e *env) admin() auth.Session {
	if sess, ok := actors.Load(e); ok {
		return sess.(auth.Session)
	}
	token, _, err := e.auth.Login("admin", e.password)
	if err != nil {
		panic(err)
	}
	// As a request would get it.
	sess, _ := e.auth.Session(token)
	actors.Store(e, sess)
	return sess
}
