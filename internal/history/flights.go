package history

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"time"

	"adsb-explorer/internal/aircraft"
	"adsb-explorer/internal/feed"
)

const (
	// FlightGap is the silence after which a hex starts a new flight.
	FlightGap = 30 * time.Minute
	// MinMessages is the fewest messages that make a flight worth recording.
	MinMessages = 3
	// FlushInterval separates the transactions that write flights.
	FlushInterval = time.Minute
	// MinFreeSpace in bytes is the free disk space below which recording pauses.
	MinFreeSpace = 200 << 20

	// Track points are at least trackSpacing apart unless the heading or
	// altitude changes by these amounts.
	trackSpacing  = 5 // seconds
	trackTurn     = 5 // degrees
	trackClimb    = 200.0
	pruneInterval = 24 * time.Hour

	// Limits on what is held in memory while writing is impossible.
	maxPendingPoints = 200_000
	maxFinished      = 5000
)

// flightState is a flight being received.
type flightState struct {
	id          int64 // 0 until written
	hex, flight string
	first, last int64
	minAlt      float64
	maxAlt      float64
	altitude    altitudeFilter
	minNM       float64
	maxNM       float64
	maxNMTime   int64
	emergency   string

	eligible bool // enough messages heard
	dirty    bool
	saved    int // points already written
	pending  []feed.Point
	lastAdd  *feed.Point
	lastDir  *float64
}

func newFlight(hex string, at int64) *flightState {
	return &flightState{
		hex: hex, first: at, last: at,
		minAlt: noAltitude, maxAlt: noAltitude, minNM: noDistance, maxNM: noDistance,
	}
}

// loadOpenFlights restores the flights that a restart interrupted.
func (s *Store) loadOpenFlights(ctx context.Context) (err error) {
	since := s.opts.Clock().Add(-FlightGap).Unix()
	rows, err := s.db.QueryContext(ctx, `SELECT id, hex, flight, first, last, min_alt, max_alt, min_nm, max_nm,
		max_nm_time, emergency, points FROM flights WHERE last >= ? ORDER BY last`, since)
	if err != nil {
		return fmt.Errorf("load open flights: %w", err)
	}
	for rows.Next() {
		f := &flightState{eligible: true}
		if err := rows.Scan(&f.id, &f.hex, &f.flight, &f.first, &f.last, &f.minAlt, &f.maxAlt,
			&f.minNM, &f.maxNM, &f.maxNMTime, &f.emergency, &f.saved); err != nil {
			return errors.Join(fmt.Errorf("load open flights: %w", err), rows.Close())
		}
		f.flight = aircraft.Callsign(f.flight)
		f.altitude.stored = f.minAlt != noAltitude
		s.active[f.hex] = f
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return fmt.Errorf("load open flights: %w", err)
	}
	return nil
}

// track updates the flights in memory from a good snapshot. It requires s.mu.
func (s *Store) track(snap feed.Snapshot) {
	if !snap.Decoder.OK {
		return
	}
	for _, a := range snap.Aircraft {
		at := before(snap.Now, a.Seen)
		f := s.active[a.Hex]
		if f != nil && at-f.last > int64(FlightGap/time.Second) {
			s.finish(f)
			f = nil
		}
		if f == nil {
			f = newFlight(a.Hex, at)
			s.active[a.Hex] = f
			f.dirty = true
		}
		s.observe(f, a, snap.Now, at)
	}
}

func before(now time.Time, age *float64) int64 {
	if age != nil {
		now = now.Add(-time.Duration(*age * float64(time.Second)))
	}
	return now.Unix()
}

func (s *Store) observe(f *flightState, a aircraft.Aircraft, now time.Time, at int64) {
	old := *f
	f.last = max(f.last, at)
	if a.Messages == nil || *a.Messages >= MinMessages {
		f.eligible = true
	}
	if a.Flight != "" {
		f.flight = a.Flight
	}
	if a.Emergency != "" {
		f.emergency = a.Emergency
	}

	alt := a.Altitude
	if a.OnGround {
		alt = new(float64)
	}
	if alt != nil {
		f.observeAltitude(*alt, at)
	}
	if nm, ok := s.distance(a); ok {
		if f.minNM == noDistance || nm < f.minNM {
			f.minNM = nm
		}
		if nm > f.maxNM {
			f.maxNM, f.maxNMTime = nm, before(now, a.SeenPos)
		}
	}

	added := s.addPoint(f, a, alt, now)
	if added || f.last != old.last || f.flight != old.flight || f.emergency != old.emergency ||
		f.minAlt != old.minAlt || f.maxAlt != old.maxAlt || f.minNM != old.minNM || f.maxNM != old.maxNM {
		f.dirty = true
	}
}

// addPoint keeps the position if it adds something to the track.
func (s *Store) addPoint(f *flightState, a aircraft.Aircraft, alt *float64, now time.Time) bool {
	if a.Lat == nil || a.Lon == nil || s.pendingPoints >= maxPendingPoints {
		return false
	}
	p := feed.Point{T: before(now, a.SeenPos), Lat: *a.Lat, Lon: *a.Lon, Alt: alt, Track: a.CurrentTrack}
	if prev := f.lastAdd; prev != nil {
		if p.T <= prev.T || (p.Lat == prev.Lat && p.Lon == prev.Lon) {
			return false
		}
		turned := a.Track != nil && f.lastDir != nil &&
			math.Abs(math.Remainder(*a.Track-*f.lastDir, 360)) >= trackTurn
		climbed := alt != nil && (prev.Alt == nil || math.Abs(*alt-*prev.Alt) >= trackClimb)
		if p.T-prev.T < trackSpacing && !turned && !climbed {
			return false
		}
	}
	f.pending = append(f.pending, p)
	f.lastAdd, f.lastDir = &p, a.Track
	s.pendingPoints++
	return true
}

// finish queues a flight that is over for writing. It requires s.mu.
func (s *Store) finish(f *flightState) {
	delete(s.active, f.hex)
	if f.eligible && f.dirty && len(s.finished) < maxFinished {
		s.finished = append(s.finished, f)
		return
	}
	s.pendingPoints -= len(f.pending)
}

// Flush writes everything recorded since the last flush in one transaction and
// prunes old flights once a day.
func (s *Store) Flush(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.flush(ctx)
}

// flush requires s.mu. A failure keeps the data for the next attempt.
func (s *Store) flush(ctx context.Context) error {
	now := s.opts.Clock()
	s.lastFlush = now
	for _, f := range s.active {
		if now.Unix()-f.last > int64(FlightGap/time.Second) {
			s.finish(f)
		}
	}
	if !s.haveSpace() {
		return nil
	}

	// Cutting the flush off halfway on shutdown would only lose data.
	ctx = context.WithoutCancel(ctx)
	write := s.finished
	for _, f := range s.active {
		if f.eligible && f.dirty {
			write = append(write[:len(write):len(write)], f)
		}
	}
	if len(write) > 0 || len(s.pendingDays) > 0 || s.recordDirty {
		ids := make([]int64, len(write))
		err := inTx(ctx, s.db, func(tx *sql.Tx) error {
			if err := s.writeStatistics(ctx, tx); err != nil {
				return err
			}
			for i, f := range write {
				id, err := writeFlight(ctx, tx, f)
				if err != nil {
					return err
				}
				ids[i] = id
			}
			return nil
		})
		if err != nil {
			err = fmt.Errorf("record history: %w", err)
			s.setStatus(func(st *status) { st.flushErr = err })
			return err
		}
		for i, f := range write {
			f.id, f.dirty = ids[i], false
			f.saved += len(f.pending)
			s.pendingPoints -= len(f.pending)
			f.pending = nil
		}
		s.finished = nil
		s.pendingDays, s.recordDirty = make(map[string]*pendingDay), false
	}
	if err := s.prune(ctx, now); err != nil {
		return err
	}
	// Everything is written, so no earlier failure still applies.
	s.setStatus(func(st *status) { st.dayErr, st.flushErr = nil, nil })
	return nil
}

// unwritten describes what is held in memory only. It requires s.mu.
func (s *Store) unwritten() (flights, points, days int) {
	flights, points, days = len(s.finished), s.pendingPoints, len(s.pendingDays)
	for _, f := range s.active {
		if f.eligible && f.dirty {
			flights++
		}
	}
	return flights, points, days
}

func writeFlight(ctx context.Context, tx *sql.Tx, f *flightState) (int64, error) {
	id := f.id
	args := []any{
		f.hex, f.flight, searchKey(f.flight), f.first, f.last, f.minAlt, f.maxAlt,
		f.minNM, f.maxNM, f.maxNMTime, f.emergency, f.saved + len(f.pending),
	}
	if id == 0 {
		res, err := tx.ExecContext(ctx, `INSERT INTO flights (hex, flight, call_key, first, last, min_alt, max_alt,
			min_nm, max_nm, max_nm_time, emergency, points) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, args...)
		if err != nil {
			return 0, err
		}
		if id, err = res.LastInsertId(); err != nil {
			return 0, err
		}
	} else if _, err := tx.ExecContext(ctx, `UPDATE flights SET hex = ?, flight = ?, call_key = ?, first = ?, last = ?,
		min_alt = ?, max_alt = ?, min_nm = ?, max_nm = ?, max_nm_time = ?, emergency = ?, points = ?
		WHERE id = ?`, append(args, id)...); err != nil {
		return 0, err
	}
	if len(f.pending) > 0 {
		if _, err := tx.ExecContext(ctx, "INSERT INTO track (flight_id, seq, data) VALUES (?, ?, ?)",
			id, f.saved, encodeTrack(f.pending)); err != nil {
			return 0, err
		}
	}
	return id, nil
}

// prune applies the retention periods once a day. The all-time record stays.
func (s *Store) prune(ctx context.Context, now time.Time) error {
	if !s.lastPrune.IsZero() && now.Sub(s.lastPrune) < pruneInterval {
		return nil
	}
	today := now.In(s.opts.TimeZone)
	err := inTx(ctx, s.db, func(tx *sql.Tx) error {
		run := func(statement string, arg any) error {
			_, err := tx.ExecContext(ctx, statement, arg)
			return err
		}
		// Which aircraft were seen only matters while their day lasts.
		if err := run("DELETE FROM seen WHERE day < ?", today.Format(dayLayout)); err != nil {
			return err
		}
		if days := s.opts.StatsDays; days > 0 {
			if err := run("DELETE FROM days WHERE day < ?", today.AddDate(0, 0, -days).Format(dayLayout)); err != nil {
				return err
			}
		}
		days := s.opts.HistoryDays
		if days <= 0 {
			return nil
		}
		cutoff := now.AddDate(0, 0, -days).Unix()
		if err := run("DELETE FROM track WHERE flight_id IN (SELECT id FROM flights WHERE last < ?)", cutoff); err != nil {
			return err
		}
		return run("DELETE FROM flights WHERE last < ?", cutoff)
	})
	if err != nil {
		err = fmt.Errorf("prune history: %w", err)
		s.setStatus(func(st *status) { st.flushErr = err })
		return err
	}
	s.lastPrune = now
	return nil
}
