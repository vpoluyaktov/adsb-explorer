package lookup_test

// Time is virtual (testing/synctest), so TTLs and backoff run instantly.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"adsb-explorer/internal/lookup"
)

type provider struct {
	mu    sync.Mutex
	calls []string
	times []time.Time
	err   error
	hold  chan struct{}
}

func (p *provider) record(key string) error {
	p.mu.Lock()
	p.calls = append(p.calls, key)
	p.times = append(p.times, time.Now())
	err, hold := p.err, p.hold
	p.mu.Unlock()
	if hold != nil {
		<-hold
	}
	return err
}

func (p *provider) Aircraft(_ context.Context, hex string) (lookup.Aircraft, error) {
	return lookup.Aircraft{Registration: "N-" + hex}, p.record(hex)
}

func (p *provider) Route(_ context.Context, callsign string) (lookup.Route, error) {
	return lookup.Route{Airline: "Example Air", Origin: &lookup.Airport{IATA: "AAA"},
		Destination: &lookup.Airport{IATA: "BBB"}}, p.record(callsign)
}

func (p *provider) count() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.calls)
}

func (p *provider) fail(err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.err = err
}

type stored struct {
	data    []byte
	fetched time.Time
}

type cache struct {
	mu   sync.Mutex
	rows map[string]stored
	err  error
}

func (c *cache) LoadAircraft(_ context.Context, hex string) ([]byte, time.Time, bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	row, ok := c.rows[hex]
	return row.data, row.fetched, ok, c.err
}

func (c *cache) SaveAircraft(_ context.Context, hex string, data []byte, fetched time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.err != nil {
		return c.err
	}
	if c.rows == nil {
		c.rows = map[string]stored{}
	}
	c.rows[hex] = stored{data, fetched}
	return nil
}

func service(p lookup.Provider, c lookup.AircraftCache) *lookup.Service {
	return lookup.NewService(lookup.Options{Provider: p, Cache: c, Logger: slog.New(slog.DiscardHandler)})
}

func get(s *lookup.Service, hex, callsign string) lookup.Response {
	return s.Lookup(context.Background(), hex, callsign)
}

func encode(t *testing.T, r lookup.Response) string {
	t.Helper()
	b, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestValidation(t *testing.T) {
	for _, hex := range []string{"abc123", "ABCDEF", "000001"} {
		if !lookup.ValidHex(hex) {
			t.Errorf("hex %q rejected", hex)
		}
	}
	for _, hex := range []string{"", "abc12", "abc1234", "~abc12", "~abc123", "abcdeg", "abc123\n", " abc123", "../../"} {
		if lookup.ValidHex(hex) {
			t.Errorf("hex %q accepted", hex)
		}
	}
	for _, callsign := range []string{"AB", "ABC123", "ABCD1234"} {
		if !lookup.ValidCallsign(callsign) {
			t.Errorf("callsign %q rejected", callsign)
		}
	}
	for _, callsign := range []string{"", "A", "ABCD12345", "abc123", "AB C", "AB-1", "AB/..", "AB\n", "AB?x=1"} {
		if lookup.ValidCallsign(callsign) {
			t.Errorf("callsign %q accepted", callsign)
		}
	}
}

func TestResponseShapes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := &provider{}
		s := service(p, nil)
		want := `{"aircraft":{"status":"ok","registration":"N-abc123"},"route":{"status":"ok","airline":"Example Air","origin":{"iata":"AAA"},"destination":{"iata":"BBB"}}}`
		if got := encode(t, get(s, "ABC123", "TEST1")); got != want {
			t.Errorf("got %s", got)
		}
		want = `{"aircraft":{"status":"ok","registration":"N-abc123"},"route":{"status":"unknown"}}`
		if got := encode(t, get(s, "abc123", "")); got != want {
			t.Errorf("without callsign: %s", got)
		}
		// Hex case does not split the cache.
		if p.count() != 2 {
			t.Errorf("calls %v", p.calls)
		}
		want = `{"aircraft":{"status":"disabled"},"route":{"status":"disabled"}}`
		if got := encode(t, get(service(nil, nil), "abc123", "TEST1")); got != want {
			t.Errorf("disabled: %s", got)
		}
	})
}

// Expiry of known and unknown entries, for aircraft and routes.
func TestTTLs(t *testing.T) {
	tests := []struct {
		name     string
		err      error
		aircraft time.Duration
		status   lookup.Status
	}{
		{"known", nil, 30 * 24 * time.Hour, lookup.StatusOK},
		{"unknown", lookup.ErrNotFound, 24 * time.Hour, lookup.StatusUnknown},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				p := &provider{err: tt.err}
				s := service(p, &cache{})
				check := func(callsign string, calls int) {
					t.Helper()
					r := get(s, "abc123", callsign)
					if r.Aircraft.Status != tt.status || (callsign != "" && r.Route.Status != tt.status) {
						t.Errorf("status %s/%s", r.Aircraft.Status, r.Route.Status)
					}
					if p.count() != calls {
						t.Fatalf("after %v: %d calls, want %d", tt.name, p.count(), calls)
					}
				}
				check("TEST1", 2)
				time.Sleep(time.Hour - 2*time.Second)
				check("TEST1", 2)
				time.Sleep(2 * time.Second)
				check("TEST1", 3) // the route only
				time.Sleep(tt.aircraft - time.Hour - 2*time.Second)
				check("", 3)
				time.Sleep(3 * time.Second)
				check("", 4)
			})
		})
	}
}

func TestAircraftCacheSurvivesRestartAndRoutesAreNotPersisted(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, c := &provider{}, &cache{}
		get(service(p, c), "abc123", "TEST1")
		if len(c.rows) != 1 {
			t.Fatalf("persisted: %v", c.rows)
		}
		if _, ok := c.rows["abc123"]; !ok {
			t.Fatalf("persisted: %v", c.rows)
		}
		time.Sleep(time.Minute)
		r := get(service(p, c), "abc123", "TEST1")
		if r.Aircraft.Status != lookup.StatusOK || r.Aircraft.Registration != "N-abc123" || p.count() != 3 {
			t.Errorf("after restart: %+v, calls %v", r.Aircraft, p.calls)
		}

		// An unknown aircraft is remembered as such.
		p.fail(lookup.ErrNotFound)
		get(service(p, c), "def456", "")
		time.Sleep(time.Minute)
		if got := get(service(p, c), "def456", "").Aircraft.Status; got != lookup.StatusUnknown || p.count() != 4 {
			t.Errorf("cached unknown: %s, %v", got, p.calls)
		}
		time.Sleep(24 * time.Hour)
		get(service(p, c), "def456", "")
		if p.count() != 5 {
			t.Errorf("expired unknown not refreshed: %v", p.calls)
		}
	})
}

func TestBrokenCacheDoesNotBreakLookups(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		broken := map[string]*cache{
			"error":   {err: errors.New("disk full")},
			"corrupt": {rows: map[string]stored{"abc123": {[]byte("{"), time.Now()}}},
		}
		for name, c := range broken {
			if got := get(service(&provider{}, c), "abc123", "").Aircraft.Status; got != lookup.StatusOK {
				t.Errorf("%s: %s", name, got)
			}
		}
	})
}

func TestAtMostOneUpstreamRequestPerSecond(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := &provider{}
		s := service(p, nil)
		var wg sync.WaitGroup
		for i := range 8 {
			wg.Go(func() { get(s, fmt.Sprintf("abc%03d", i), fmt.Sprintf("TEST%d", i)) })
		}
		wg.Wait()
		if len(p.times) < 2 {
			t.Fatal("no requests")
		}
		slices.SortFunc(p.times, time.Time.Compare)
		for i := 1; i < len(p.times); i++ {
			if gap := p.times[i].Sub(p.times[i-1]); gap < time.Second {
				t.Errorf("requests %d and %d are %v apart", i-1, i, gap)
			}
		}
		// The queue is bounded: the rest are refused, not delayed for ever.
		if len(p.times) > 11 {
			t.Errorf("%d requests queued", len(p.times))
		}
	})
}

func TestConcurrentLookupsShareOneCall(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := &provider{hold: make(chan struct{})}
		s := service(p, nil)
		results := make(chan lookup.Status, 10)
		for range 10 {
			go func() { results <- get(s, "abc123", "").Aircraft.Status }()
		}
		synctest.Wait()
		close(p.hold)
		for range 10 {
			if got := <-results; got != lookup.StatusOK {
				t.Errorf("status %s", got)
			}
		}
		if p.count() != 1 {
			t.Errorf("%d upstream calls", p.count())
		}
	})
}

// The first caller going away must not fail the others or lose the result.
func TestCancelledCaller(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := &provider{hold: make(chan struct{})}
		s := service(p, nil)
		ctx, cancel := context.WithCancel(context.Background())
		first := make(chan lookup.Status)
		go func() { first <- s.Lookup(ctx, "abc123", "").Aircraft.Status }()
		synctest.Wait()
		cancel()
		if got := <-first; got != lookup.StatusUnavailable {
			t.Errorf("cancelled caller: %s", got)
		}
		close(p.hold)
		synctest.Wait()
		if got := get(s, "abc123", "").Aircraft.Status; got != lookup.StatusOK || p.count() != 1 {
			t.Errorf("%s after %d calls", got, p.count())
		}
	})
}

func TestBackoff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := &provider{err: errors.New("offline")}
		s := service(p, nil)
		hex := 0
		attempt := func() (lookup.Status, bool) {
			hex++
			before := p.count()
			status := get(s, fmt.Sprintf("a%05d", hex), "").Aircraft.Status
			return status, p.count() > before
		}
		if status, sent := attempt(); status != lookup.StatusUnavailable || !sent {
			t.Fatalf("first: %s %v", status, sent)
		}
		// Doubles from 5 s and stops at 5 minutes; nothing is sent meanwhile.
		for _, pause := range []time.Duration{5, 10, 20, 40, 80, 160, 300, 300} {
			time.Sleep(pause*time.Second - time.Millisecond)
			if status, sent := attempt(); status != lookup.StatusUnavailable || sent {
				t.Fatalf("during %ds backoff: %s, sent %v", pause, status, sent)
			}
			time.Sleep(time.Millisecond)
			if _, sent := attempt(); !sent {
				t.Fatalf("not retried after %ds", pause)
			}
		}
		time.Sleep(5 * time.Minute)
		p.fail(nil)
		if status, _ := attempt(); status != lookup.StatusOK {
			t.Fatalf("recovery: %s", status)
		}
		// Success resets the delay.
		p.fail(errors.New("offline"))
		time.Sleep(time.Second)
		attempt()
		time.Sleep(5 * time.Second)
		if _, sent := attempt(); !sent {
			t.Error("backoff not reset")
		}
	})
}

func TestRetryAfterIsHonoured(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := &provider{err: &lookup.RateLimitError{RetryAfter: 10 * time.Minute}}
		s := service(p, nil)
		get(s, "abc123", "")
		p.fail(nil)
		time.Sleep(10*time.Minute - time.Second)
		if got := get(s, "def456", "").Aircraft.Status; got != lookup.StatusUnavailable || p.count() != 1 {
			t.Errorf("%s, %v", got, p.calls)
		}
		time.Sleep(time.Second)
		// Errors are not cached: the same key works once the pause is over.
		if got := get(s, "abc123", "").Aircraft.Status; got != lookup.StatusOK {
			t.Errorf("%s", got)
		}
	})
}

// A request already waiting for its slot is dropped when an earlier one fails.
func TestQueuedRequestRespectsBackoff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := &provider{err: errors.New("offline")}
		r := get(service(p, nil), "abc123", "TEST1")
		if r.Aircraft.Status != lookup.StatusUnavailable || r.Route.Status != lookup.StatusUnavailable || p.count() != 1 {
			t.Errorf("%+v, %v", r, p.calls)
		}
	})
}

// Cached answers are served while upstream is down.
func TestCachedWhileOffline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := &provider{}
		s := service(p, nil)
		get(s, "abc123", "TEST1")
		p.fail(errors.New("offline"))
		time.Sleep(2 * time.Second)
		get(s, "def456", "")
		r := get(s, "abc123", "TEST1")
		if r.Aircraft.Status != lookup.StatusOK || r.Route.Status != lookup.StatusOK {
			t.Errorf("%+v", r)
		}
	})
}
