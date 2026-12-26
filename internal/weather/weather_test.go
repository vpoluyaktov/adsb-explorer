package weather

import (
	"bytes"
	"compress/gzip"
	"crypto/rand"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Synthetic reports only: invented stations around lat 10, lon 20.
var t0 = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

const header = "raw_text,station_id,observation_time,latitude,longitude,sky_cover,altim_in_hg,sky_cover\n"

func row(station string, at time.Time, inches string) string {
	return `"METAR ` + station + `, ""quoted""",` + station + "," + at.Format("2006-01-02T15:04:05.000Z") + ",10.0,20.0,BKN," + inches + ",\n"
}

type fake struct {
	mu       sync.Mutex
	body     []byte
	etag     string
	status   int
	requests []*http.Request
	hold     chan struct{}
}

func (f *fake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.requests = append(f.requests, r.Clone(r.Context()))
	hold := f.hold
	body, etag, status := f.body, f.etag, f.status
	f.mu.Unlock()
	if hold != nil {
		<-hold
	}
	switch {
	case status != 0:
		w.WriteHeader(status)
	case etag != "" && r.Header.Get("If-None-Match") == etag:
		w.WriteHeader(http.StatusNotModified)
	default:
		w.Header().Set("ETag", etag)
		_, _ = w.Write(body) // a lost answer fails the test that waits for it
	}
}

func (f *fake) set(change func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change()
}

func (f *fake) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.requests)
}

func packed(text string) []byte {
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	if _, err := z.Write([]byte(text)); err != nil {
		panic(err)
	}
	if err := z.Close(); err != nil {
		panic(err)
	}
	return b.Bytes()
}

type rig struct {
	*Service
	fake    *fake
	now     atomic.Int64
	station string
	logs    bytes.Buffer
}

func newRig(t *testing.T, text string) *rig {
	t.Helper()
	r := &rig{fake: &fake{body: packed(text)}, station: "KXXX"}
	r.now.Store(t0.Unix())
	server := httptest.NewServer(r.fake)
	t.Cleanup(server.Close)
	r.Service = New(Options{URL: server.URL + "/data/cache/metars.cache.csv.gz", Station: func() string { return r.station },
		Clock:  func() time.Time { return time.Unix(r.now.Load(), 0) },
		Logger: slog.New(slog.NewTextHandler(&r.logs, nil))})
	t.Cleanup(r.Close)
	return r
}

func (r *rig) add(d time.Duration) { r.now.Add(int64(d / time.Second)) }

// get asks, waits for a download it may have started, and asks again.
func (r *rig) get() Report {
	r.Get()
	r.fetches.Wait()
	return r.Get()
}

func want(t *testing.T, got Report, altimeter float64, at time.Time) {
	t.Helper()
	expected := Report{Available: true, Station: "KXXX", Altimeter: altimeter, ObservedAt: at.Unix(), Source: "Aviation Weather Center"}
	if got != expected {
		t.Errorf("%+v, want %+v", got, expected)
	}
}

func TestWholeFileAndNewestRow(t *testing.T) {
	t.Parallel()
	r := newRig(t, "No errors\n3 results\n"+header+
		row("KXXX", t0.Add(-30*time.Minute), "29.80")+
		row("KXXX", t0.Add(-10*time.Minute), "29.92126")+
		row("KXXX", t0.Add(-20*time.Minute), "30.10")+
		row("KXXX", t0.Add(-time.Minute), "")+
		row("KXXX", t0.Add(-time.Minute), "24.99")+
		row("KXXX", t0.Add(-time.Minute), "32.01")+
		row("KXXX", t0.Add(-time.Minute), "NaN")+
		row("KXXX", t0.Add(time.Hour), "30.00")+
		"short,KXXX\n"+
		row("KYYY", t0, "30.20"))
	want(t, r.get(), 29.92, t0.Add(-10*time.Minute))
	req := r.fake.requests[0]
	if req.URL.RequestURI() != "/data/cache/metars.cache.csv.gz" || req.Method != http.MethodGet ||
		req.Header.Get("User-Agent") != "flight-map/1.0" {
		t.Errorf("%s %s %v", req.Method, req.URL, req.Header)
	}
	r.station = ""
	if got := r.Get(); got != (Report{}) {
		t.Errorf("without a primary airport: %+v", got)
	}
}

func TestColumnOrderDoesNotMatter(t *testing.T) {
	t.Parallel()
	r := newRig(t, "altim_in_hg,observation_time,extra,station_id\n30.05,"+t0.Format(time.RFC3339)+",x,KXXX\n")
	want(t, r.get(), 30.05, t0)
}

func TestSpacingUnchangedFileAndFailures(t *testing.T) {
	t.Parallel()
	r := newRig(t, header+row("KXXX", t0, "29.92"))
	r.fake.etag = `"v1"`
	want(t, r.get(), 29.92, t0)
	r.add(10*time.Minute - time.Second)
	r.get()
	if r.fake.count() != 1 {
		t.Fatalf("%d requests within 10 minutes", r.fake.count())
	}
	r.add(time.Second)
	want(t, r.get(), 29.92, t0) // 304
	if r.fake.count() != 2 || r.fake.requests[1].Header.Get("If-None-Match") != `"v1"` {
		t.Fatalf("not conditional: %v", r.fake.requests[len(r.fake.requests)-1].Header)
	}
	for _, failure := range []func(){
		func() { r.fake.status = 503 },
		func() { r.fake.status, r.fake.etag, r.fake.body = 0, `"v2"`, []byte("not gzip") },
		func() { r.fake.body = packed("nothing,useful\n1,2\n") },
		func() { r.fake.body = packed(header)[:10] },
	} {
		r.fake.set(failure)
		r.add(10 * time.Minute)
		want(t, r.get(), 29.92, t0)
		before := r.fake.count()
		r.add(9 * time.Minute)
		r.get()
		if r.fake.count() != before {
			t.Error("asked again within 10 minutes of a failure")
		}
		r.add(-9 * time.Minute)
	}
	if n := strings.Count(r.logs.String(), "weather not loaded"); n != 1 {
		t.Errorf("logged %d times: %s", n, r.logs.String())
	}
	// A newer file without the station, or without its pressure, keeps the value.
	r.fake.set(func() { r.fake.body = packed(header + row("KXXX", t0.Add(time.Hour), "")) })
	r.add(10 * time.Minute)
	want(t, r.get(), 29.92, t0)
	if !strings.Contains(r.logs.String(), "loaded again") {
		t.Error(r.logs.String())
	}
}

func TestOldReportsAreNotShown(t *testing.T) {
	t.Parallel()
	r := newRig(t, header+row("KXXX", t0, "29.92"))
	r.get()
	r.add(2 * time.Hour)
	want(t, r.get(), 29.92, t0)
	r.add(time.Second)
	if got := r.get(); got != (Report{}) {
		t.Errorf("past 2 hours: %+v", got)
	}
}

func TestSizeLimits(t *testing.T) {
	t.Parallel()
	noise := make([]byte, maxPacked+1)
	if _, err := rand.Read(noise); err != nil {
		t.Fatal(err)
	}
	valid := header + row("KXXX", t0, "29.92")
	for name, body := range map[string][]byte{
		"compressed": packed(valid + string(noise)),
		"unpacked":   packed(valid + strings.Repeat("\n", maxUnpacked)),
	} {
		r := newRig(t, "")
		r.fake.body = body
		if got := r.get(); got.Available || !strings.Contains(r.logs.String(), "larger than") {
			t.Errorf("%s: %+v %s", name, got, r.logs.String())
		}
	}
}

func TestOneDownloadAndNobodyWaits(t *testing.T) {
	t.Parallel()
	r := newRig(t, header+row("KXXX", t0, "29.92"))
	r.fake.hold = make(chan struct{})
	var wg sync.WaitGroup
	for range 50 {
		wg.Go(func() {
			if got := r.Get(); got.Available {
				t.Errorf("%+v", got)
			}
		})
	}
	wg.Wait() // all answered while the download is held back
	r.add(time.Hour)
	r.Get() // still one at a time
	close(r.fake.hold)
	r.fetches.Wait()
	if r.fake.count() != 1 {
		t.Errorf("%d requests", r.fake.count())
	}
}

func TestCloseEndsADownload(t *testing.T) {
	t.Parallel()
	r := newRig(t, "")
	r.fake.hold = make(chan struct{})
	defer close(r.fake.hold)
	r.Get()
	done := make(chan struct{})
	go func() { defer close(done); r.Close() }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Close waits for the server")
	}
	r.add(time.Hour)
	r.Get()
}
