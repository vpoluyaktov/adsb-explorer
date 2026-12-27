package history

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"time"

	"adsb-explorer/internal/feed"
)

const (
	// ReplayMaxRange bounds one request for tracks, ActivityMaxRange one for
	// activity: a day can have 25 hours.
	ReplayMaxRange   = 2 * time.Hour
	ActivityMaxRange = 25 * time.Hour
	// ActivityStep is the length of one count of an activity answer.
	ActivityStep = 5 * time.Minute

	// SourceReceiver marks flights heard by the own receiver.
	SourceReceiver = "receiver"

	// maxReplayPoints bounds the memory of one answer. 14 aircraft that add a
	// point every second for two hours stay below it.
	maxReplayPoints = 150_000
	// cacheAge is how far back a range has to end to be taken as settled: after
	// that nothing not yet counted as a flight can be added to it.
	cacheAge = FlightGap
)

// ErrTooLarge means a range holds more than an answer may.
var ErrTooLarge = errors.New("the range holds too many points")

// ReplayPoints is written as [t, lat, lon, alt, track] per point, with null for
// what is unknown.
type ReplayPoints []feed.Point

// MarshalJSON implements json.Marshaler.
func (p ReplayPoints) MarshalJSON() ([]byte, error) {
	out := append(make([]byte, 0, 40*len(p)+2), '[')
	degrees := func(v float64) []byte {
		return strconv.AppendFloat(out, math.Round(v*coordScale)/coordScale, 'f', -1, 64)
	}
	for i, q := range p {
		if i > 0 {
			out = append(out, ',')
		}
		out = append(strconv.AppendInt(append(out, '['), q.T, 10), ',')
		out = append(degrees(q.Lat), ',')
		out = append(degrees(q.Lon), ',')
		if q.Alt == nil {
			out = append(out, "null"...)
		} else {
			out = strconv.AppendInt(out, int64(math.Round(*q.Alt)), 10)
		}
		out = append(out, ',')
		if q.Track == nil {
			out = append(out, "null"...)
		} else {
			out = strconv.AppendInt(out, int64(*q.Track), 10)
		}
		out = append(out, ']')
	}
	return append(out, ']'), nil
}

// ReplayFlight is a flight with the part of its track that a range needs.
type ReplayFlight struct {
	// ID is 0 for a flight that has not been written yet.
	ID           int64        `json:"id"`
	Hex          string       `json:"hex"`
	Flight       string       `json:"flight,omitempty"`
	Registration string       `json:"registration,omitempty"`
	Type         string       `json:"type,omitempty"`
	Emergency    string       `json:"emergency"`
	Source       string       `json:"source"`
	First        time.Time    `json:"first"`
	Last         time.Time    `json:"last"`
	Points       ReplayPoints `json:"points"`
}

// Replay is the flights with a position in a range.
type Replay struct {
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
	// Flights is sorted by first time and never nil.
	Flights []ReplayFlight `json:"flights"`
	// Settled is set when the answer will not change any more.
	Settled bool `json:"-"`
}

// Activity counts the aircraft heard in each step of a range.
type Activity struct {
	From   time.Time `json:"from"`
	To     time.Time `json:"to"`
	Step   int       `json:"step"`
	Counts []int     `json:"counts"`
	// First and Last are the oldest and newest time there is any flight of.
	First *time.Time `json:"first,omitempty"`
	Last  *time.Time `json:"last,omitempty"`
}

// flightKey identifies a flight both in memory and in the database: its first
// time never changes.
type flightKey struct {
	hex   string
	first int64
}

// held is a flight as memory has it.
type held struct {
	id        int64
	flight    string
	emergency string
	last      int64
	active    bool
	located   bool         // has a position, written or not
	points    []feed.Point // not written yet
}

// inMemory copies the flights that may belong to from..to, and tells the oldest
// and newest time of all. It holds mu only for the copy. Reading the database
// afterwards, a flush in between only makes some things appear twice.
func (s *Store) inMemory(from, to int64, points bool) (flights map[flightKey]held, oldest, newest int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	flights = make(map[flightKey]held)
	add := func(f *flightState, active bool) {
		if !f.eligible {
			return
		}
		if oldest == 0 || f.first < oldest {
			oldest = f.first
		}
		newest = max(newest, f.last)
		if f.first > to+MaxPositionAge || f.last < from {
			return
		}
		h := held{id: f.id, flight: f.flight, emergency: f.emergency, last: f.last, active: active,
			located: f.saved+len(f.pending) > 0}
		if points {
			h.points = slices.Clone(f.pending)
		}
		flights[flightKey{f.hex, f.first}] = h
	}
	for _, f := range s.finished {
		add(f, false)
	}
	for _, f := range s.active {
		add(f, true)
	}
	return flights, oldest, newest
}

// between selects the flights in the database that may belong to from..to. Its
// parameters come from betweenArgs. The + keeps SQLite to the index on first,
// which bounds both ends.
const between = " WHERE f.first >= ? AND f.first <= ? AND +f.last >= ?"

func (s *Store) betweenArgs(ctx context.Context, from, to int64) ([]any, error) {
	var longest int64
	if err := s.db.QueryRowContext(ctx, maxDurationSQL).Scan(&longest); err != nil {
		return nil, err
	}
	return []any{from - longest, to + MaxPositionAge, from}, nil
}

// Replay returns the flights with a position from from up to but not including
// to, with those points and the one before and after. It reads one track at a
// time, so that the recorder gets the database in between.
func (s *Store) Replay(ctx context.Context, from, to time.Time) (Replay, error) {
	out := Replay{From: from.UTC(), To: to.UTC(), Flights: []ReplayFlight{}}
	start, end := from.Unix(), to.Unix()
	memory, _, _ := s.inMemory(start, end, true)
	stored, err := s.storedFlights(ctx, start, end)
	if err != nil {
		return Replay{}, fmt.Errorf("replay: %w", err)
	}
	// Flights with nothing new enough in the database, or nothing at all.
	found := make(map[flightKey]bool, len(stored))
	for _, f := range stored {
		found[flightKey{f.Hex, f.First.Unix()}] = true
	}
	for key, h := range memory {
		if found[key] {
			continue
		}
		f := Flight{ID: h.id, Hex: key.hex, First: time.Unix(key.first, 0).UTC()}
		if err := s.describe(ctx, &f); err != nil {
			return Replay{}, fmt.Errorf("replay: %w", err)
		}
		stored = append(stored, f)
	}

	out.Settled = to.Before(s.opts.Clock().Add(-cacheAge)) && s.Recording()
	total := 0
	for _, f := range stored {
		h, live := memory[flightKey{f.Hex, f.First.Unix()}]
		var points []feed.Point
		if f.ID != 0 {
			if points, err = s.Track(ctx, f.ID); err != nil {
				return Replay{}, fmt.Errorf("replay: %w", err)
			}
		}
		if live {
			f.Flight, f.Emergency = h.flight, h.emergency
			f.Last = time.Unix(max(h.last, f.Last.Unix()), 0).UTC()
			points = append(points, h.points...)
			if h.active || len(h.points) > 0 && h.points[0].T <= end {
				out.Settled = false
			}
		}
		window := window(points, start, end)
		if window == nil {
			continue
		}
		if total += len(window); total > maxReplayPoints {
			return Replay{}, ErrTooLarge
		}
		out.Flights = append(out.Flights, ReplayFlight{
			ID: f.ID, Hex: f.Hex, Flight: f.Flight, Registration: f.Registration, Type: f.Type,
			Emergency: f.Emergency, Source: SourceReceiver, First: f.First, Last: f.Last, Points: window,
		})
	}
	slices.SortFunc(out.Flights, func(a, b ReplayFlight) int {
		return cmp.Or(a.First.Compare(b.First), cmp.Compare(a.ID, b.ID), cmp.Compare(a.Hex, b.Hex))
	})
	return out, nil
}

// window returns the points from start up to end with one more on each side, or
// nil if there is none inside. The result does not share memory with points.
func window(points []feed.Point, start, end int64) []feed.Point {
	byTime := func(a, b feed.Point) int { return cmp.Compare(a.T, b.T) }
	slices.SortStableFunc(points, byTime)
	points = slices.CompactFunc(points, func(a, b feed.Point) bool { return a.T == b.T })
	at := func(t int64) int {
		i, _ := slices.BinarySearchFunc(points, feed.Point{T: t}, byTime)
		return i
	}
	low, high := at(start), at(end)
	if low == high {
		return nil
	}
	return slices.Clone(points[max(low-1, 0):min(high+1, len(points))])
}

func (s *Store) storedFlights(ctx context.Context, start, end int64) ([]Flight, error) {
	args, err := s.betweenArgs(ctx, start, end)
	if err != nil {
		return nil, err
	}
	return s.queryFlights(ctx, selectFlights+between, args...)
}

// describe fills in what is known about a flight that is only in memory, or was
// not selected.
func (s *Store) describe(ctx context.Context, f *Flight) error {
	var cached []byte
	err := s.db.QueryRowContext(ctx, "SELECT data FROM aircraft_cache WHERE hex = ?", f.Hex).Scan(&cached)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	var a cachedAircraft
	// A damaged cache entry only costs the registration and type.
	if len(cached) > 0 && json.Unmarshal(cached, &a) == nil {
		f.Registration, f.Type = a.Registration, a.ICAOType
	}
	return nil
}

// Activity counts the aircraft heard in each step from from to to, from the
// first and last time of the flights alone.
func (s *Store) Activity(ctx context.Context, from, to time.Time) (Activity, error) {
	start, end := from.Unix(), to.Unix()
	step := int64(ActivityStep / time.Second)
	out := Activity{From: from.UTC(), To: to.UTC(), Step: int(step), Counts: make([]int, (end-start+step-1)/step)}
	memory, oldest, newest := s.inMemory(start, end, false)
	fail := func(err error) (Activity, error) { return Activity{}, fmt.Errorf("activity: %w", err) }

	args, err := s.betweenArgs(ctx, start, end)
	if err != nil {
		return fail(err)
	}
	rows, err := s.db.QueryContext(ctx, "SELECT f.hex, f.first, f.last FROM flights f"+between, args...)
	if err != nil {
		return fail(err)
	}
	last := make(map[flightKey]int64)
	for rows.Next() {
		var key flightKey
		var heard int64
		if err := rows.Scan(&key.hex, &key.first, &heard); err != nil {
			return fail(errors.Join(err, rows.Close()))
		}
		last[key] = heard
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return fail(err)
	}
	for key, h := range memory {
		last[key] = max(last[key], h.last)
	}
	for key, heard := range last {
		if key.first >= end || heard < start {
			continue
		}
		for i := max(key.first-start, 0) / step; i <= (min(heard, end-1)-start)/step; i++ {
			out.Counts[i]++
		}
	}

	// Each from its own index.
	var dbOldest, dbNewest sql.NullInt64
	if err := errors.Join(
		s.db.QueryRowContext(ctx, "SELECT MIN(first) FROM flights").Scan(&dbOldest),
		s.db.QueryRowContext(ctx, "SELECT MAX(last) FROM flights").Scan(&dbNewest),
	); err != nil {
		return fail(err)
	}
	if dbOldest.Valid && (oldest == 0 || dbOldest.Int64 < oldest) {
		oldest = dbOldest.Int64
	}
	newest = max(newest, dbNewest.Int64)
	if oldest != 0 {
		a, b := time.Unix(oldest, 0).UTC(), time.Unix(newest, 0).UTC()
		out.First, out.Last = &a, &b
	}
	return out, nil
}

// Days lists the days there is something to replay of.
type Days struct {
	// Days is sorted, in the server's time zone, and never nil.
	Days  []string   `json:"days"`
	First *time.Time `json:"first,omitempty"`
	Last  *time.Time `json:"last,omitempty"`
}

// Days returns the days on which a flight with a position was received; one
// across midnight counts for both. It asks about one day at a time, so that the
// recorder gets the database in between however long the history is.
func (s *Store) Days(ctx context.Context) (Days, error) {
	out := Days{Days: []string{}}
	memory, _, _ := s.inMemory(0, math.MaxInt64-MaxPositionAge, false)
	fail := func(err error) (Days, error) { return Days{}, fmt.Errorf("replay days: %w", err) }
	var oldest, newest int64
	include := func(first, last int64) {
		if oldest == 0 || first < oldest {
			oldest = first
		}
		newest = max(newest, last)
	}
	for _, bound := range []struct {
		statement string
		found     func(int64)
	}{
		{"SELECT first FROM flights WHERE points > 0 ORDER BY first LIMIT 1", func(t int64) { include(t, t) }},
		{"SELECT last FROM flights WHERE points > 0 ORDER BY last DESC LIMIT 1", func(t int64) { include(t, t) }},
	} {
		var t int64
		switch err := s.db.QueryRowContext(ctx, bound.statement).Scan(&t); {
		case err == nil:
			bound.found(t)
		case !errors.Is(err, sql.ErrNoRows):
			return fail(err)
		}
	}
	for key, h := range memory {
		if h.located {
			include(key.first, h.last)
		}
	}
	if oldest == 0 {
		return out, nil
	}
	a, b := time.Unix(oldest, 0).UTC(), time.Unix(newest, 0).UTC()
	out.First, out.Last = &a, &b

	var longest int64
	if err := s.db.QueryRowContext(ctx, maxDurationSQL).Scan(&longest); err != nil {
		return fail(err)
	}
	// Calendar days as midnight UTC, which dayStart takes.
	date := func(t time.Time) time.Time {
		y, m, d := t.In(s.opts.TimeZone).Date()
		return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	}
	for day := date(a); !day.After(date(b)); day = day.AddDate(0, 0, 1) {
		start := dayStart(day, s.opts.TimeZone).Unix()
		end := dayStart(day.AddDate(0, 0, 1), s.opts.TimeZone).Unix()
		received := false
		for key, h := range memory {
			received = received || h.located && key.first < end && h.last >= start
		}
		if !received {
			err := s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM flights
				WHERE first >= ? AND first < ? AND +last >= ? AND points > 0)`, start-longest, end, start).Scan(&received)
			if err != nil {
				return fail(err)
			}
		}
		if received {
			out.Days = append(out.Days, day.Format(dayLayout))
		}
	}
	return out, nil
}
