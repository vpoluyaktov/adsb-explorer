// Package lookup resolves aircraft and flight routes on demand, with caching,
// request coalescing, rate limiting and backoff.
package lookup

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Status describes the outcome of one lookup.
type Status string

// Lookup outcomes.
const (
	StatusOK          Status = "ok"
	StatusUnknown     Status = "unknown"
	StatusUnavailable Status = "unavailable"
	StatusDisabled    Status = "disabled"
)

// Aircraft is registry data about an airframe.
type Aircraft struct {
	Registration string `json:"registration,omitempty"`
	Type         string `json:"type,omitempty"`
	ICAOType     string `json:"icao_type,omitempty"`
	Manufacturer string `json:"manufacturer,omitempty"`
	Owner        string `json:"owner,omitempty"`
	Country      string `json:"country,omitempty"`
}

// Airport is one end of a route.
type Airport struct {
	IATA string `json:"iata,omitempty"`
	ICAO string `json:"icao,omitempty"`
	Name string `json:"name,omitempty"`
	City string `json:"city,omitempty"`
}

// Route is the route usually flown under a callsign.
type Route struct {
	Airline     string   `json:"airline,omitempty"`
	Origin      *Airport `json:"origin,omitempty"`
	Destination *Airport `json:"destination,omitempty"`
}

// AircraftResult carries aircraft fields only when Status is ok.
type AircraftResult struct {
	Status Status `json:"status"`
	*Aircraft
}

// RouteResult carries route fields only when Status is ok.
type RouteResult struct {
	Status Status `json:"status"`
	*Route
}

// Response is the answer to one lookup.
type Response struct {
	Aircraft AircraftResult `json:"aircraft"`
	Route    RouteResult    `json:"route"`
}

// Disabled is the response when lookups are turned off.
func Disabled() Response {
	return Response{Aircraft: AircraftResult{Status: StatusDisabled}, Route: RouteResult{Status: StatusDisabled}}
}

var (
	hexPattern      = regexp.MustCompile(`^[0-9a-fA-F]{6}$`)
	callsignPattern = regexp.MustCompile(`^[A-Z0-9]{2,8}$`)
)

// ValidHex reports whether hex is an ICAO address that can be looked up.
func ValidHex(hex string) bool { return hexPattern.MatchString(hex) }

// ValidCallsign reports whether callsign can be looked up.
func ValidCallsign(callsign string) bool { return callsignPattern.MatchString(callsign) }

// AircraftCache persists aircraft data. Routes must never be stored in it.
// Empty data records an unknown aircraft.
type AircraftCache interface {
	LoadAircraft(ctx context.Context, hex string) (data []byte, fetched time.Time, found bool, err error)
	SaveAircraft(ctx context.Context, hex string, data []byte, fetched time.Time) error
}

const (
	// AircraftTTL is how long known aircraft are cached.
	AircraftTTL = 30 * 24 * time.Hour
	// UnknownAircraftTTL is how long unknown aircraft are cached.
	UnknownAircraftTTL = 24 * time.Hour
	// RouteTTL is how long routes, known or not, are cached in memory.
	RouteTTL = time.Hour
	// MinInterval separates upstream requests.
	MinInterval = time.Second
	// MinBackoff and MaxBackoff bound the pause after upstream failures.
	MinBackoff = 5 * time.Second
	MaxBackoff = 5 * time.Minute

	maxQueueDelay = 10 * time.Second
	maxMemory     = 1000
	cacheTimeout  = 2 * time.Second
)

var errUnavailable = errors.New("upstream unavailable")

// Options configures a Service. All fields are optional.
type Options struct {
	// Provider is the upstream; nil disables lookups.
	Provider Provider
	// Cache persists aircraft; without it they are cached in memory only.
	Cache  AircraftCache
	Clock  func() time.Time
	Logger *slog.Logger
	// Wait pauses for the rate limit; nil means a real timer.
	Wait func(ctx context.Context, d time.Duration) error
}

type entry struct {
	value   any // Aircraft or Route; nil means unknown
	expires time.Time
}

type call struct {
	done  chan struct{}
	value any
	err   error
}

// Service answers lookups.
type Service struct {
	opts Options

	mu           sync.Mutex
	memory       map[string]entry
	calls        map[string]*call
	nextSlot     time.Time
	backoff      time.Duration
	backoffUntil time.Time
}

// NewService returns a Service.
func NewService(opts Options) *Service {
	if opts.Clock == nil {
		opts.Clock = time.Now
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	if opts.Wait == nil {
		opts.Wait = wait
	}
	return &Service{opts: opts, memory: make(map[string]entry), calls: make(map[string]*call)}
}

func wait(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// Lookup resolves hex and, if not empty, callsign. Both must be valid.
func (s *Service) Lookup(ctx context.Context, hex, callsign string) Response {
	if s.opts.Provider == nil {
		return Disabled()
	}
	res := Response{Route: RouteResult{Status: StatusUnknown}}
	var wg sync.WaitGroup
	if callsign != "" {
		wg.Go(func() { res.Route = s.route(ctx, callsign) })
	}
	res.Aircraft = s.aircraft(ctx, strings.ToLower(hex))
	wg.Wait()
	return res
}

func (s *Service) aircraft(ctx context.Context, hex string) AircraftResult {
	value, err := s.resolve(ctx, "a:"+hex, func(ctx context.Context) (any, error) {
		if e, ok := s.loadCached(ctx, hex); ok {
			s.remember("a:"+hex, e)
			return e.value, nil
		}
		var value any
		data := []byte{}
		err := s.upstream(ctx, func(ctx context.Context) error {
			a, err := s.opts.Provider.Aircraft(ctx, hex)
			if err == nil {
				value = a
			}
			return err
		})
		if err != nil {
			return nil, err
		}
		now := s.opts.Clock()
		ttl := UnknownAircraftTTL
		if value != nil {
			ttl = AircraftTTL
			if data, err = json.Marshal(value); err != nil {
				return nil, err
			}
		}
		s.remember("a:"+hex, entry{value: value, expires: now.Add(ttl)})
		s.saveCached(ctx, hex, data, now)
		return value, nil
	})
	if err != nil {
		return AircraftResult{Status: StatusUnavailable}
	}
	if a, ok := value.(Aircraft); ok {
		return AircraftResult{Status: StatusOK, Aircraft: &a}
	}
	return AircraftResult{Status: StatusUnknown}
}

func (s *Service) route(ctx context.Context, callsign string) RouteResult {
	key := "r:" + callsign
	value, err := s.resolve(ctx, key, func(ctx context.Context) (any, error) {
		var value any
		err := s.upstream(ctx, func(ctx context.Context) error {
			r, err := s.opts.Provider.Route(ctx, callsign)
			if err == nil {
				value = r
			}
			return err
		})
		if err != nil {
			return nil, err
		}
		s.remember(key, entry{value: value, expires: s.opts.Clock().Add(RouteTTL)})
		return value, nil
	})
	if err != nil {
		return RouteResult{Status: StatusUnavailable}
	}
	if r, ok := value.(Route); ok {
		return RouteResult{Status: StatusOK, Route: &r}
	}
	return RouteResult{Status: StatusUnknown}
}

// resolve answers from memory, or runs fetch once for all concurrent callers.
func (s *Service) resolve(ctx context.Context, key string, fetch func(context.Context) (any, error)) (any, error) {
	s.mu.Lock()
	if e, ok := s.memory[key]; ok && s.opts.Clock().Before(e.expires) {
		s.mu.Unlock()
		return e.value, nil
	}
	c, running := s.calls[key]
	if !running {
		c = &call{done: make(chan struct{})}
		s.calls[key] = c
		// The shared call outlives the client that happened to start it.
		shared := context.WithoutCancel(ctx)
		go func() {
			c.value, c.err = fetch(shared)
			s.mu.Lock()
			delete(s.calls, key)
			s.mu.Unlock()
			close(c.done)
		}()
	}
	s.mu.Unlock()

	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-c.done:
		return c.value, c.err
	}
}

// upstream runs request within the rate limit and backoff. ErrNotFound is
// reported as success.
func (s *Service) upstream(ctx context.Context, request func(context.Context) error) error {
	s.mu.Lock()
	now := s.opts.Clock()
	slot := s.nextSlot
	if slot.Before(now) {
		slot = now
	}
	delay := slot.Sub(now)
	if now.Before(s.backoffUntil) || delay > maxQueueDelay {
		s.mu.Unlock()
		return errUnavailable
	}
	s.nextSlot = slot.Add(MinInterval)
	s.mu.Unlock()

	if delay > 0 {
		if err := s.opts.Wait(ctx, delay); err != nil {
			return err
		}
		// A request queued before a failure must not go out during the backoff.
		s.mu.Lock()
		blocked := s.opts.Clock().Before(s.backoffUntil)
		s.mu.Unlock()
		if blocked {
			return errUnavailable
		}
	}

	err := request(ctx)

	s.mu.Lock()
	defer s.mu.Unlock()
	if err == nil || errors.Is(err, ErrNotFound) {
		s.backoff = 0
		return nil
	}
	s.backoff = min(max(2*s.backoff, MinBackoff), MaxBackoff)
	pause := s.backoff
	var limited *RateLimitError
	if errors.As(err, &limited) {
		pause = max(pause, limited.RetryAfter)
	}
	s.backoffUntil = s.opts.Clock().Add(pause)
	s.opts.Logger.Warn("lookup failed", "error", err, "retry_in", pause)
	return err
}

func (s *Service) remember(key string, e entry) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.memory) >= maxMemory {
		now := s.opts.Clock()
		for k, old := range s.memory {
			if !now.Before(old.expires) {
				delete(s.memory, k)
			}
		}
		// Still full: evict arbitrary entries.
		for k := range s.memory {
			if len(s.memory) < maxMemory {
				break
			}
			delete(s.memory, k)
		}
	}
	s.memory[key] = e
}

func (s *Service) loadCached(ctx context.Context, hex string) (entry, bool) {
	if s.opts.Cache == nil {
		return entry{}, false
	}
	ctx, cancel := context.WithTimeout(ctx, cacheTimeout)
	defer cancel()
	data, fetched, found, err := s.opts.Cache.LoadAircraft(ctx, hex)
	if err != nil {
		s.opts.Logger.Warn("read aircraft cache", "error", err)
		return entry{}, false
	}
	if !found {
		return entry{}, false
	}
	e := entry{expires: fetched.Add(UnknownAircraftTTL)}
	if len(data) > 0 {
		var a Aircraft
		if err := json.Unmarshal(data, &a); err != nil {
			s.opts.Logger.Warn("decode cached aircraft", "error", err)
			return entry{}, false
		}
		e = entry{value: a, expires: fetched.Add(AircraftTTL)}
	}
	return e, s.opts.Clock().Before(e.expires)
}

func (s *Service) saveCached(ctx context.Context, hex string, data []byte, fetched time.Time) {
	if s.opts.Cache == nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, cacheTimeout)
	defer cancel()
	if err := s.opts.Cache.SaveAircraft(ctx, hex, data, fetched); err != nil {
		s.opts.Logger.Warn("write aircraft cache", "error", err)
	}
}
