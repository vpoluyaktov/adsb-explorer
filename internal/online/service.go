// Package online adds aircraft that the own antenna does not hear, from
// adsb.lol or the OpenSky Network. They are held in memory only and never mixed with own reception.
//
// The service is asked only when a page asks for the list, at most one request
// at a time and one per interval for everybody, within a daily quota. The
// receiver position is never sent.
package online

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"adsb-explorer/internal/feed"
)

// States of a Response.
const (
	StateOK          = "ok"
	StateLimit       = "limit"
	StateUnavailable = "unavailable"
	StateOff         = "off"

	// SourceName names where the aircraft come from unless said otherwise.
	SourceName = "adsb.lol"

	// ReasonCredentials is why the state is "unavailable" when the service
	// refuses the credentials.
	ReasonCredentials = "credentials"

	maxAgeSeconds = 60
	// keepFor is how long the last list is served.
	keepFor    = time.Minute
	maxBackoff = 5 * time.Minute
	// How long an answer waits for a running request: longer when there is
	// no current list to fall back on.
	firstWait = 10 * time.Second
	freshWait = 3 * time.Second
	// early lets a page whose timer runs slightly short still start the
	// request. The quota is counted, so it cannot be exceeded by this.
	early = 500 * time.Millisecond
	// Low aircraft that stop reporting have most likely landed, so their
	// positions expire sooner: feet and seconds.
	lowAltitude, lowMaxAge = 1000, 20
)

// Aircraft is one aircraft reported by the service. Seen and SeenPos are ages
// in seconds.
type Aircraft struct {
	Hex          string   `json:"hex"`
	Flight       string   `json:"flight,omitempty"`
	Registration string   `json:"registration,omitempty"`
	Type         string   `json:"type,omitempty"`
	Squawk       string   `json:"squawk,omitempty"`
	Lat          float64  `json:"lat"`
	Lon          float64  `json:"lon"`
	Altitude     *float64 `json:"altitude,omitempty"`
	Speed        *float64 `json:"speed,omitempty"`
	Track        *float64 `json:"track,omitempty"`
	VertRate     *float64 `json:"vert_rate,omitempty"`
	Seen         *float64 `json:"seen,omitempty"`
	SeenPos      float64  `json:"seen_pos"`
}

// Response is what a page receives.
type Response struct {
	State string    `json:"state"`
	Time  time.Time `json:"time"`
	// Refresh is how many seconds later to ask again.
	Refresh int    `json:"refresh"`
	Source  string `json:"source"`
	// Reason says more about state "unavailable", if anything is known.
	Reason string `json:"reason,omitempty"`
	// Resumes is when requests start again, in state "limit".
	Resumes *time.Time `json:"resumes,omitempty"`
	// Quota is absent in state "off" only.
	Quota *Quota `json:"quota,omitempty"`
	// Aircraft is sorted by hex and never nil.
	Aircraft []Aircraft `json:"aircraft"`
}

// Quota is what all pages together have left of the day's requests.
type Quota struct {
	Limit int `json:"limit"`
	Left  int `json:"left"`
	// Resets is when the next day's quota starts, or later if the service says
	// to wait longer. It is absent when the service's day is not known.
	Resets *time.Time `json:"resets,omitempty"`
}

// Off is the answer while the feature is not available.
func Off(now time.Time) Response {
	return Response{State: StateOff, Time: now.UTC().Truncate(time.Second), Refresh: 60, Source: SourceName, Aircraft: []Aircraft{}}
}

// Options configures a Service. Source, Radius, DailyLimit and DataDir are
// required.
type Options struct {
	Source   Source
	Lat, Lon float64 // of the receiver; they stay here
	// Radius in nm of the circle around the receiver.
	Radius     int
	DailyLimit int // in the units of Cost
	DataDir    string
	// Name of the source, SourceName if empty, and the file for its count,
	// FileName if empty.
	Name, File string
	// Cost of one request, 1 if 0.
	Cost int
	// DayUnknown is set when nobody says when the service's day starts.
	DayUnknown bool
	// Allowance is what the service grants a day, for a Source that reports
	// what is left of it.
	Allowance int
	Clock     func() time.Time
	Logger    *slog.Logger
}

// Service shares one list among all pages.
type Service struct {
	opts Options
	path string

	ctx     context.Context
	cancel  context.CancelFunc
	fetches sync.WaitGroup

	mu       sync.Mutex
	closed   bool
	count    record // requests used
	recorded record // as last written
	list     []Aircraft
	trails   map[string][]feed.Point
	listAt   time.Time
	asked    time.Time // start of the last request
	retry    time.Time // no request before
	failures int
	limited  bool // the service said that the quota is used up
	state    string
	reason   string
	pending  chan struct{} // closed when the running request ends

	firstWait, freshWait time.Duration
}

// New returns a Service. Close it to store the request count.
func New(opts Options) *Service {
	if opts.Clock == nil {
		opts.Clock = time.Now
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	opts.Name, opts.File = cmp.Or(opts.Name, SourceName), cmp.Or(opts.File, FileName)
	opts.Cost = max(opts.Cost, 1)
	s := &Service{opts: opts, path: filepath.Join(opts.DataDir, opts.File), state: StateOK, trails: map[string][]feed.Point{}, firstWait: firstWait, freshWait: freshWait}
	s.ctx, s.cancel = context.WithCancel(context.Background())
	count, err := loadRecord(s.path, opts.Clock(), opts.DailyLimit)
	if err != nil {
		opts.Logger.Warn("online aircraft paused until tomorrow", "error", err)
		// Replaces the unreadable file, so that tomorrow starts normally.
		if err := saveRecord(s.path, count); err != nil {
			opts.Logger.Warn("online request count not stored", "error", err)
		}
	}
	s.count, s.recorded = count, count
	return s
}

// Source is the name of the service that is asked.
func (s *Service) Source() string { return s.opts.Name }

// interval between requests, longer as the day's quota runs low.
func (s *Service) interval() time.Duration {
	switch {
	case s.count.Used*5 >= s.opts.DailyLimit*4:
		return time.Minute
	case s.count.Used*2 >= s.opts.DailyLimit:
		return 20 * time.Second
	}
	return 10 * time.Second
}

// Get starts a request when one is due and waits a moment for it or for one
// already running, so that a page does not always see the list before the
// latest. While requests fail it answers at once.
func (s *Service) Get(ctx context.Context) Response {
	s.mu.Lock()
	now := s.opts.Clock()
	s.start(now)
	pending := s.pending
	wait := s.freshWait
	if now.Sub(s.listAt) > keepFor {
		wait = s.firstWait
	}
	if s.failures > 0 {
		pending = nil
	}
	s.mu.Unlock()
	if pending != nil {
		select {
		case <-pending:
		case <-ctx.Done():
		case <-time.After(wait):
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.answer(s.opts.Clock())
}

// start begins a request if one is due. It requires s.mu.
func (s *Service) start(now time.Time) {
	if today := block(now); today > s.count.Block {
		s.count = record{Block: today}
		// A wait the service asked for does not end with the day.
		if !s.limited || !now.Before(s.retry) {
			s.limited, s.retry, s.failures = false, time.Time{}, 0
		}
	}
	// The wait a service of unknown day asked for is over, so its day has
	// started; what it reports next corrects this.
	if s.opts.DayUnknown && s.limited && !now.Before(s.retry) {
		s.count.Used, s.limited = 0, false
	}
	if s.closed || s.pending != nil || s.count.Used+s.opts.Cost > s.opts.DailyLimit ||
		now.Before(s.retry) || now.Sub(s.asked) < s.interval()-early {
		return
	}
	s.count.Used += s.opts.Cost
	s.asked = now
	s.pending = make(chan struct{})
	s.fetches.Go(s.fetch)
}

// fetch makes one request. Only one runs at a time, so it alone writes the
// count while the service is open.
func (s *Service) fetch() {
	s.mu.Lock()
	var write *record
	if s.count.Block != s.recorded.Block || s.count.Used > s.recorded.Used {
		more := (reserve - 1) * s.opts.Cost
		ahead := record{Block: s.count.Block, Used: min(s.count.Used+more, max(s.opts.DailyLimit, s.count.Used))}
		write = &ahead
	}
	s.mu.Unlock()
	if write != nil {
		if err := saveRecord(s.path, *write); err != nil {
			s.opts.Logger.Warn("online request count not stored", "error", err)
		} else {
			s.mu.Lock()
			s.recorded = *write
			s.mu.Unlock()
		}
	}

	lat, lon, radius := coarse(s.opts.Lat, s.opts.Lon, s.opts.Radius)
	list, err := s.opts.Source.Aircraft(s.ctx, lat, lon, radius)

	s.mu.Lock()
	defer s.mu.Unlock()
	defer func() {
		close(s.pending)
		s.pending = nil
	}()
	now := s.opts.Clock()
	if err == nil {
		s.list, s.listAt = s.nearby(list), now
		s.extendTrails(now)
		s.failures, s.retry, s.limited = 0, time.Time{}, false
		s.correct()
		s.enter(StateOK, "", nil)
		return
	}
	if s.ctx.Err() != nil {
		return // shutting down
	}
	s.failures++
	wait := min(s.interval()<<min(s.failures-1, 10), maxBackoff)
	var busy tooMany
	if errors.As(err, &busy) && busy.after > 0 {
		wait = busy.after
	}
	reason := ""
	if errors.Is(err, errCredentials) {
		// Retrying soon would not help and could get the account locked.
		reason, wait = ReasonCredentials, maxBackoff
	}
	// A long pause asked for means that the quota is used up there.
	s.limited = busy.after > maxBackoff
	s.retry = now.Add(wait)
	if s.limited {
		s.enter(StateLimit, "", err)
	} else {
		s.enter(StateUnavailable, reason, err)
	}
}

// correct takes over what the service says is left. It requires s.mu.
func (s *Service) correct() {
	source, ok := s.opts.Source.(interface{ Remaining() (int, bool) })
	if !ok {
		return
	}
	left, ok := source.Remaining()
	if !ok {
		return
	}
	used := max(s.opts.DailyLimit-left, 0)
	// A limit set below the allowance is our own: the service having more left
	// does not undo what was used of it.
	if s.opts.DailyLimit < s.opts.Allowance {
		used = max(used, s.count.Used)
	}
	s.count.Used = used
}

// enter logs a change of state once. It requires s.mu.
func (s *Service) enter(state, reason string, err error) {
	if state == s.state && reason == s.reason {
		return
	}
	s.state, s.reason = state, reason
	if err != nil {
		// Errors of the client name neither the URL nor the key.
		s.opts.Logger.Warn("online aircraft paused", "state", state, "reason", err)
		return
	}
	s.opts.Logger.Info("online aircraft available again")
}

// nearby drops what is outside the wanted circle around the real position, and
// low aircraft with an old position. Ages are those the service reported: the
// time until the next answer does not count.
func (s *Service) nearby(list []Aircraft) []Aircraft {
	out := make([]Aircraft, 0, len(list))
	for _, a := range list {
		landed := a.Altitude != nil && *a.Altitude < lowAltitude && a.SeenPos > lowMaxAge
		if !landed && distanceNM(s.opts.Lat, s.opts.Lon, a.Lat, a.Lon) <= float64(s.opts.Radius) {
			out = append(out, a)
		}
	}
	slices.SortStableFunc(out, func(a, b Aircraft) int { return strings.Compare(a.Hex, b.Hex) })
	return slices.CompactFunc(out, func(a, b Aircraft) bool { return a.Hex == b.Hex })
}

// seconds rounds an age up to a moment later.
func seconds(age float64, elapsed time.Duration) float64 {
	return float64(int((age+elapsed.Seconds())*10+0.5)) / 10
}

// answer requires s.mu.
func (s *Service) answer(now time.Time) Response {
	r := Response{
		State: StateOK, Time: now.UTC().Truncate(time.Second), Source: s.opts.Name,
		Refresh: int(s.interval() / time.Second), Aircraft: []Aircraft{},
	}
	// A count from an earlier day is not used up any more.
	used, day := s.count.Used, s.count.Block
	if today := block(now); today > day {
		used, day = 0, today
	}
	nextDay := time.Unix((day+1)*blockSeconds, 0)
	cost := s.opts.Cost
	quota := Quota{Limit: s.opts.DailyLimit / cost, Left: max(s.opts.DailyLimit-used, 0) / cost}
	resets := nextDay

	var resumes time.Time
	if used+cost > s.opts.DailyLimit && s.pending == nil {
		resumes = nextDay
	}
	if s.limited && now.Before(s.retry) {
		quota.Left = 0
		// A wait beyond the day in which it was asked for outlasts the quota.
		if s.retry.After(time.Unix((block(s.asked)+1)*blockSeconds, 0)) {
			resets = s.retry
		}
		if resumes.IsZero() || s.retry.After(resumes) {
			resumes = s.retry
		}
	}
	if !s.opts.DayUnknown {
		resets = resets.UTC().Truncate(time.Second)
		quota.Resets = &resets
	}
	r.Quota = &quota
	switch {
	case !resumes.IsZero():
	case s.failures > 0:
		r.State, r.Reason = StateUnavailable, s.reason
		if rest := s.retry.Sub(now); rest > 0 {
			r.Refresh = int((rest + time.Second - 1) / time.Second)
		}
	}
	if !resumes.IsZero() {
		resumes = resumes.UTC().Truncate(time.Second)
		r.State, r.Resumes, r.Refresh = StateLimit, &resumes, 60
	}
	if elapsed := now.Sub(s.listAt); !s.listAt.IsZero() && elapsed <= keepFor {
		for _, a := range s.list {
			a.SeenPos = seconds(a.SeenPos, elapsed)
			if a.SeenPos > maxAgeSeconds {
				continue
			}
			if a.Seen != nil {
				seen := seconds(*a.Seen, elapsed)
				a.Seen = &seen
			}
			r.Aircraft = append(r.Aircraft, a)
		}
	}
	return r
}

// Close ends a running request and stores the exact count.
func (s *Service) Close() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	s.mu.Unlock()
	s.cancel()
	s.fetches.Wait()

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.count != s.recorded {
		if err := saveRecord(s.path, s.count); err != nil {
			s.opts.Logger.Warn("online request count not stored", "error", err)
		}
	}
}
