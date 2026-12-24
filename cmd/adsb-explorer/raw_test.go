package main

import (
	"context"
	"io"
	"net/http"
	"net/http/cookiejar"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"adsb-explorer/internal/modes/modestest"
)

// The running app: the raw stream takes known addresses from the feed, and the
// feed does not care what happens to the raw stream.
func TestRawStreamIsServed(t *testing.T) {
	port, err := modestest.Listen()
	if err != nil {
		t.Fatal(err)
	}
	defer port.Close()
	dir := t.TempDir()
	address := freeAddress(t)
	input := filepath.Join(dir, "aircraft.json")
	write(t, filepath.Join(dir, "config.json"), `{"listen":"`+address+`","aircraft_json":"`+input+
		`","data_dir":"data","lookups":false,"raw_address":"`+port.Address()+`"}`)
	write(t, input, `{"now":`+strconv.FormatInt(time.Now().Unix(), 10)+
		`,"aircraft":[{"hex":"abc123","messages":10,"seen":0}]}`)
	base, stop := serve(t, dir, address)
	defer stop()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Jar: jar, Timeout: 30 * time.Second}
	post(t, client, base+"/api/login",
		`{"username":"admin","password":"`+read(t, filepath.Join(dir, "data", "initial-password.txt"))+`"}`)
	snapshot := func() string {
		res, err := client.Get(base + "/api/snapshot")
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatal(err)
		}
		if err := res.Body.Close(); err != nil {
			t.Fatal(err)
		}
		return string(body)
	}
	waitFor(t, "the aircraft", func() bool { return strings.Contains(snapshot(), "abc123") })
	if port.Clients() != 0 {
		t.Error("connected without a watcher")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	// A client for the socket without the request timeout.
	conn, res, err := websocket.Dial(ctx, base+"/ws/raw",
		&websocket.DialOptions{HTTPClient: &http.Client{Jar: jar}})
	if err != nil {
		t.Fatalf("%v %v", err, res)
	}
	defer func() { _ = conn.CloseNow() }()
	conn.SetReadLimit(1 << 20)
	readUntil := func(want string) string {
		for {
			_, data, err := conn.Read(ctx)
			if err != nil {
				t.Fatalf("waiting for %s: %v", want, err)
			}
			if strings.Contains(string(data), want) {
				return string(data)
			}
		}
	}
	readUntil(`"state":"ok"`)
	waitFor(t, "the connection", func() bool { return port.Clients() == 1 })
	port.Send(modestest.Beast(modestest.Short(4).Seal(0xabc123), 100))
	if got := readUntil(`"n":1`); !strings.Contains(got, `"icao":"abc123"`) {
		t.Errorf("known aircraft: %s", got)
	}
	port.Close()
	readUntil(`"state":"error"`)
	if !strings.Contains(snapshot(), "abc123") {
		t.Error("the feed lost its aircraft")
	}
}
