package online

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Synthetic positions only.
const homeLat, homeLon = 10.123456, 20.654321

var t0 = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

type clock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

type source struct {
	calls atomic.Int32
	mu    sync.Mutex
	err   error
	list  []Aircraft
	block chan struct{}
}

func (s *source) set(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.err = err
}

func (s *source) Aircraft(ctx context.Context, _, _ float64, _ int) ([]Aircraft, error) {
	s.calls.Add(1)
	if s.block != nil {
		select {
		case <-s.block:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.list, s.err
}

type rig struct {
	*Service
	src   *source
	clock *clock
	logs  *bytes.Buffer
	opts  Options
}

func newRig(t *testing.T, limit int) *rig {
	t.Helper()
	r := &rig{clock: &clock{now: t0}, logs: &bytes.Buffer{}, src: &source{list: []Aircraft{
		{Hex: "abc124", Lat: 10.7, Lon: 20.7, SeenPos: 2},
		{Hex: "abc123", Lat: 10.2, Lon: 20.7, SeenPos: 1},
		{Hex: "abc123", Lat: 10.2, Lon: 20.7, SeenPos: 1},
		{Hex: "abc999", Lat: 12.5, Lon: 20.7}, // outside the radius
	}}}
	r.opts = Options{Source: r.src, Lat: homeLat, Lon: homeLon, Radius: 100, DailyLimit: limit,
		DataDir: t.TempDir(), Clock: r.clock.Now, Logger: slog.New(slog.NewTextHandler(r.logs, nil))}
	r.Service = New(r.opts)
	t.Cleanup(func() { r.Close() })
	return r
}

// get asks and waits for the request it may have started.
func (r *rig) get() Response {
	r.Get(context.Background())
	r.fetches.Wait()
	return r.Get(context.Background())
}

func (r *rig) restart(crash bool) {
	if !crash {
		r.Close()
	}
	r.Service = New(r.opts)
}

func (r *rig) used() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.count.Used
}

func TestCoarsePointCoversTheCircle(t *testing.T) {
	t.Parallel()
	for _, p := range [][2]float64{{10, 20}, {10.24, 20.24}, {-10.26, -20.74}, {0.1, -0.1}, {64.13, 21.9},
		{78.2, 15.6}, {89.9, 0.3}, {-89.9, 100}, {10.1, 179.9}, {10.1, -179.9}, {0, 180}} {
		for _, radius := range []int{10, 100, 200} {
			lat, lon, wide := coarse(p[0], p[1], radius)
			if wide > 250 || math.Mod(lat, 0.5) != 0 || math.Mod(lon, 0.5) != 0 {
				t.Fatalf("%v r%d: %v %v r%d", p, radius, lat, lon, wide)
			}
			if need := distanceNM(lat, lon, p[0], p[1]) + float64(radius); need > float64(wide) {
				t.Errorf("%v r%d: asked %d, needs %.1f", p, radius, wide, need)
			}
		}
	}
}

// Everything that is sent is the same all over a grid cell.
func TestRequestDoesNotDependOnThePositionInTheCell(t *testing.T) {
	t.Parallel()
	lat, lon, radius := coarse(10, 20.5, 100)
	for dlat := -0.24; dlat <= 0.24; dlat += 0.04 {
		for dlon := -0.24; dlon <= 0.24; dlon += 0.04 {
			a, b, c := coarse(10+dlat, 20.5+dlon, 100)
			if a != lat || b != lon || c != radius {
				t.Fatalf("%v %v: %v %v %d", dlat, dlon, a, b, c)
			}
		}
	}
}

func TestListIsFilteredSortedAndAges(t *testing.T) {
	t.Parallel()
	r := newRig(t, 500)
	got := r.Get(context.Background()) // the first answer waits
	if got.State != StateOK || got.Refresh != 10 || got.Source != "adsb.lol" || len(got.Aircraft) != 2 ||
		got.Aircraft[0].Hex != "abc123" {
		t.Fatalf("%+v", got)
	}
	r.fetches.Wait()
	r.src.set(errors.New("down"))
	r.clock.add(30 * time.Second)
	if got = r.get(); got.State != StateUnavailable || len(got.Aircraft) != 2 || got.Aircraft[0].SeenPos != 31 {
		t.Fatalf("%+v", got)
	}
	r.clock.add(29 * time.Second)
	if got = r.get(); len(got.Aircraft) != 1 || got.Aircraft[0].Hex != "abc123" {
		t.Errorf("a position older than 60 s: %+v", got.Aircraft)
	}
	r.clock.add(2 * time.Second)
	if got = r.get(); got.Aircraft == nil || len(got.Aircraft) != 0 {
		t.Errorf("a list older than 60 s: %+v", got.Aircraft)
	}
}

func TestManyPagesOneRequest(t *testing.T) {
	t.Parallel()
	r := newRig(t, 500)
	r.src.block = make(chan struct{})
	var wg sync.WaitGroup
	for range 50 {
		wg.Go(func() {
			if got := r.Get(context.Background()); len(got.Aircraft) != 2 {
				t.Errorf("%+v", got)
			}
		})
	}
	time.Sleep(50 * time.Millisecond)
	close(r.src.block)
	wg.Wait()
	for range 9 {
		r.clock.add(time.Second)
		r.get()
	}
	if n := r.src.calls.Load(); n != 1 {
		t.Errorf("%d requests", n)
	}
}

func TestIntervalsAndQuota(t *testing.T) {
	t.Parallel()
	r := newRig(t, 10)
	var waits []int
	var got Response
	for range 10 {
		got = r.get()
		waits = append(waits, got.Refresh)
		r.clock.add(time.Duration(got.Refresh) * time.Second)
	}
	want := []int{10, 10, 10, 10, 20, 20, 20, 60, 60, 60}
	for i, w := range want[:9] {
		if waits[i] != w {
			t.Fatalf("intervals %v", waits)
		}
	}
	midnight := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	if got = r.get(); got.State != StateLimit || got.Resumes == nil || !got.Resumes.Equal(midnight) || r.src.calls.Load() != 10 {
		t.Fatalf("%+v after %d requests", got, r.src.calls.Load())
	}
	r.restart(false)
	if got = r.get(); got.State != StateLimit || r.src.calls.Load() != 10 {
		t.Fatalf("a restart reset the quota: %+v", got)
	}
	r.clock.add(midnight.Sub(r.clock.Now()) - time.Second)
	if got = r.get(); got.State != StateLimit {
		t.Errorf("a second early: %+v", got)
	}
	r.clock.add(time.Second)
	if got = r.get(); got.State != StateOK || r.src.calls.Load() != 11 || r.used() != 1 {
		t.Errorf("next day: %+v used %d", got, r.used())
	}
}

func TestCountSurvivesRestartsWithoutAWriteForEachRequest(t *testing.T) {
	t.Parallel()
	r := newRig(t, 500)
	path := filepath.Join(r.opts.DataDir, FileName)
	written := map[string]bool{}
	for range 25 {
		r.get()
		r.clock.add(10 * time.Second)
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		written[string(data)] = true
	}
	if len(written) != 3 {
		t.Errorf("%d different records for 25 requests", len(written))
	}
	r.restart(true)
	if r.used() < 25 || r.used() > 35 {
		t.Errorf("after a crash: %d", r.used())
	}
	before := r.used()
	r.restart(false)
	if r.used() != before {
		t.Errorf("after a stop: %d, not %d", r.used(), before)
	}
}

func TestUnreadableCountGivesNoFreshQuota(t *testing.T) {
	t.Parallel()
	r := newRig(t, 500)
	if err := os.WriteFile(filepath.Join(r.opts.DataDir, FileName), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	r.restart(true)
	if got := r.get(); got.State != StateLimit || r.src.calls.Load() != 0 {
		t.Fatalf("%+v", got)
	}
	r.restart(true)
	r.clock.add(24 * time.Hour)
	if got := r.get(); got.State != StateOK {
		t.Errorf("next day: %+v", got)
	}
}

func TestClockThatWasFarAhead(t *testing.T) {
	t.Parallel()
	r := newRig(t, 500)
	r.clock.add(1000 * 24 * time.Hour)
	r.get()
	r.clock.add(-1000 * 24 * time.Hour)
	r.restart(false)
	if r.count.Block != block(t0) || r.used() != 1 {
		t.Errorf("%+v", r.count)
	}
}

func TestBackoffAndTooMany(t *testing.T) {
	t.Parallel()
	r := newRig(t, 500)
	r.src.set(errors.New("down"))
	var waits []int
	for range 8 {
		got := r.get()
		if got.State != StateUnavailable {
			t.Fatalf("%+v", got)
		}
		waits = append(waits, got.Refresh)
		r.clock.add(time.Duration(got.Refresh) * time.Second)
	}
	if waits[0] != 10 || waits[1] != 20 || waits[7] != 300 {
		t.Errorf("backoff %v", waits)
	}
	if n := strings.Count(r.logs.String(), "paused"); n != 1 {
		t.Errorf("logged %d times", n)
	}
	r.src.set(tooMany{after: 90 * time.Second})
	if got := r.get(); got.State != StateUnavailable || got.Refresh != 90 {
		t.Errorf("short 429: %+v", got)
	}
	r.clock.add(90 * time.Second)
	r.src.set(tooMany{after: time.Hour})
	got := r.get()
	if got.State != StateLimit || got.Resumes == nil || !got.Resumes.Equal(r.clock.Now().Add(time.Hour)) {
		t.Errorf("long 429: %+v", got)
	}
	calls := r.src.calls.Load()
	r.clock.add(59 * time.Minute)
	r.get()
	if r.src.calls.Load() != calls {
		t.Error("asked before Retry-After")
	}
	r.clock.add(time.Minute)
	r.src.set(nil)
	if got := r.get(); got.State != StateOK {
		t.Errorf("recovered: %+v", got)
	}
}

func TestAnswersWaitForTheRunningRequest(t *testing.T) {
	t.Parallel()
	r := newRig(t, 500)
	r.get()
	newer := []Aircraft{{Hex: "def456", Lat: 10.2, Lon: 20.7}}
	// due starts a request that is held back, after setting what it will return.
	due := func() {
		r.src.mu.Lock()
		r.src.list = newer
		r.src.mu.Unlock()
		r.src.block = make(chan struct{})
		r.clock.add(9900 * time.Millisecond) // a page timer that runs short
	}

	due()
	time.AfterFunc(20*time.Millisecond, func() { close(r.src.block) })
	if got := r.Get(context.Background()); len(got.Aircraft) != 1 || got.Aircraft[0].Hex != "def456" {
		t.Errorf("the due request: %+v", got.Aircraft)
	}
	r.fetches.Wait()

	newer = nil
	due()
	r.freshWait, r.firstWait = 10*time.Millisecond, time.Hour
	if got := r.Get(context.Background()); len(got.Aircraft) != 1 || got.State != StateOK {
		t.Errorf("a slow request: %+v", got)
	}
	close(r.src.block)
	r.fetches.Wait()

	// While failing nothing is waited for.
	r.src.block = nil
	r.src.set(errors.New("down"))
	r.clock.add(10 * time.Second)
	r.get()
	r.src.block = make(chan struct{})
	r.freshWait = time.Hour
	r.clock.add(time.Minute)
	if got := r.Get(context.Background()); got.State != StateUnavailable {
		t.Errorf("failing: %+v", got)
	}
	close(r.src.block)
}

func TestCloseEndsARunningRequest(t *testing.T) {
	t.Parallel()
	r := newRig(t, 500)
	r.src.block = make(chan struct{})
	waiting := make(chan struct{})
	go func() { defer close(waiting); r.Get(context.Background()) }()
	for r.src.calls.Load() == 0 {
		time.Sleep(time.Millisecond)
	}
	r.Close()
	select {
	case <-waiting:
	case <-time.After(5 * time.Second):
		t.Fatal("a page is still waiting")
	}
	r.clock.add(time.Minute)
	r.Get(context.Background())
	if r.src.calls.Load() != 1 {
		t.Error("asked after Close")
	}
}

func TestClientRequestAndParsing(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v2/point/10.0/20.5/122" || r.URL.RawQuery != "" || r.Header.Get("x-api-key") != "k1" ||
			r.Header.Get("User-Agent") != "flight-map/1.0" || r.Header.Get("Referer") != "" || r.Header.Get("Accept-Encoding") != "gzip" {
			t.Errorf("request %s %v", r.URL, r.Header)
		}
		w.Header().Set("Content-Encoding", "gzip")
		z := gzip.NewWriter(w)
		_, err := io.WriteString(z, `{"now":1,"ac":[
			{"hex":"ABC124","flight":"TEST124 ","r":"N00001","t":"B738","squawk":"1200","lat":10.7,"lon":20.7,
			 "alt_baro":12000,"gs":320,"track":90,"baro_rate":0,"seen":1.2,"seen_pos":2},
			{"hex":"abc125","lat":10,"lon":20,"seen_pos":1,"gs":99999},
			{"hex":"~abc12","lat":10,"lon":20,"seen_pos":1},
			{"hex":"abc001","seen_pos":1},
			{"hex":"abc002","lat":10,"lon":20,"seen_pos":61},
			{"hex":"abc003","lat":10,"lon":20,"seen_pos":1,"alt_baro":"ground"},
			{"hex":"abc004","lat":95,"lon":20,"seen_pos":1},
			{"hex":"abc005","lat":"x"}, 7]}`)
		if err := errors.Join(err, z.Close()); err != nil {
			t.Error(err)
		}
	}))
	defer srv.Close()
	lat, lon, radius := coarse(homeLat, homeLon, 100)
	list, err := NewClient(srv.URL, "k1").Aircraft(context.Background(), lat, lon, radius)
	if err != nil || len(list) != 2 {
		t.Fatalf("%v %+v", err, list)
	}
	a := list[0]
	if a.Hex != "abc124" || a.Flight != "TEST124" || a.Registration != "N00001" || a.Type != "B738" ||
		*a.Altitude != 12000 || *a.Speed != 320 || *a.VertRate != 0 || a.SeenPos != 2 || list[1].Speed != nil {
		t.Errorf("%+v %+v", a, list[1])
	}
}

func TestClientErrorsNameNeitherURLNorKey(t *testing.T) {
	t.Parallel()
	const key = "secretkey"
	var elsewhere atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { elsewhere.Add(1) }))
	defer other.Close()
	var mode atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch mode.Load() {
		case "seconds":
			w.Header().Set("Retry-After", "120")
			w.WriteHeader(429)
		case "date":
			w.Header().Set("Retry-After", t0.Add(time.Hour).Format(http.TimeFormat))
			w.WriteHeader(429)
		case "status":
			w.WriteHeader(500)
		case "redirect":
			http.Redirect(w, r, other.URL, http.StatusFound)
		case "huge":
			_, _ = w.Write(bytes.Repeat([]byte(" "), maxResponse+1)) // a failed write fails the test below
		default:
			_, _ = w.Write([]byte("<html>"))
		}
	}))
	defer srv.Close()
	c := NewClient(srv.URL, key)
	c.clock = func() time.Time { return t0 }
	for name, want := range map[string]error{
		"seconds": tooMany{after: 2 * time.Minute}, "date": tooMany{after: time.Hour}, "status": statusError(500),
		"redirect": errUnreachable, "huge": errAnswer, "garbage": errAnswer,
	} {
		mode.Store(name)
		if _, err := c.Aircraft(context.Background(), 10, 20, 100); !errors.Is(err, want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if elsewhere.Load() != 0 {
		t.Error("followed a redirect to another host")
	}
	srv.Close()
	r := newRig(t, 500)
	r.opts.Source = c
	r.restart(false)
	got := r.get()
	logs := r.logs.String()
	if got.State != StateUnavailable || !strings.Contains(logs, "cannot be reached") {
		t.Fatalf("%+v %s", got, logs)
	}
	for _, secret := range []string{key, "127.0.0.1", "/v2/", "10.0", "20.5"} {
		if strings.Contains(logs, secret) {
			t.Errorf("log has %q: %s", secret, logs)
		}
	}
}
