package history

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"time"

	"adsb-explorer/internal/aircraft"
	"adsb-explorer/internal/config"
	"adsb-explorer/internal/feed"
)

const (
	// MaxRangeNM is the distance beyond which a position is implausible.
	MaxRangeNM = 300
	// MaxPositionAge in seconds limits positions used for distance records.
	MaxPositionAge = 10

	earthRadiusNM = 3440.065
	dayLayout     = "2006-01-02"
)

// Run records snapshots until ctx is cancelled. Close writes what is left.
func (s *Store) Run(ctx context.Context, updates <-chan feed.Snapshot) {
	for {
		select {
		case <-ctx.Done():
			return
		case snap := <-updates:
			// Failures are kept in the status, which logs them once per outage.
			if err := s.Record(ctx, snap); err != nil {
				s.opts.Logger.Debug("record history", "error", err)
			}
		}
	}
}

type contact struct {
	hex, flight string
	nm          float64
	time        time.Time
	altitude    *float64
}

// pendingDay is what one day has gained since the last flush.
type pendingDay struct {
	added []string
	total int // distinct aircraft of the day, including the written ones
	far   *contact
}

// Record takes in one snapshot. Everything is collected in memory and written
// in one transaction every FlushInterval.
func (s *Store) Record(ctx context.Context, snap feed.Snapshot) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.track(snap)
	dayErr := s.recordDay(ctx, snap)
	var flushErr error
	if s.opts.Clock().Sub(s.lastFlush) >= FlushInterval {
		flushErr = s.flush(ctx)
	}
	return errors.Join(dayErr, flushErr)
}

// recordDay notes aircraft first seen today and new distance maxima. It
// requires s.mu.
func (s *Store) recordDay(ctx context.Context, snap feed.Snapshot) error {
	if !snap.Decoder.OK || len(snap.Aircraft) == 0 {
		return nil
	}
	day := snap.Now.In(s.opts.TimeZone).Format(dayLayout)
	if day != s.day {
		err := s.loadDay(ctx, day)
		s.setStatus(func(st *status) { st.dayErr = err })
		if err != nil {
			return err
		}
	}

	pending := func() *pendingDay {
		p := s.pendingDays[day]
		if p == nil {
			p = &pendingDay{}
			s.pendingDays[day] = p
		}
		p.total = len(s.seen)
		return p
	}
	for _, a := range snap.Aircraft {
		if !s.seen[a.Hex] {
			s.seen[a.Hex] = true
			p := pending()
			p.added = append(p.added, a.Hex)
		}
		nm, ok := s.distance(a)
		if !ok {
			continue
		}
		newDay, newRecord := nm > s.best, s.record == nil || nm > s.record.nm
		if !newDay && !newRecord {
			continue
		}
		far := &contact{hex: a.Hex, flight: a.Flight, nm: nm, altitude: a.Altitude,
			time: snap.Now.Add(-time.Duration(*a.SeenPos * float64(time.Second)))}
		if a.OnGround {
			far.altitude = new(float64)
		}
		if newDay {
			s.best = nm
			pending().far = far
		}
		if newRecord {
			s.record, s.recordDirty = far, true
		}
	}
	return nil
}

// writeStatistics writes the pending days and record. It requires s.mu.
func (s *Store) writeStatistics(ctx context.Context, tx *sql.Tx) error {
	for day, p := range s.pendingDays {
		for _, hex := range p.added {
			if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO seen (day, hex) VALUES (?, ?)", day, hex); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO days (day, aircraft) VALUES (?, ?)
			ON CONFLICT (day) DO UPDATE SET aircraft = max(aircraft, excluded.aircraft)`, day, p.total); err != nil {
			return err
		}
		if far := p.far; far != nil {
			if _, err := tx.ExecContext(ctx, `UPDATE days SET far_hex = ?, far_flight = ?, far_nm = ?, far_time = ?, far_altitude = ?
				WHERE day = ?`, far.hex, far.flight, far.nm, far.time.Unix(), far.altitude, day); err != nil {
				return err
			}
		}
	}
	if r := s.record; r != nil && s.recordDirty {
		if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO record (id, hex, flight, nm, time, altitude)
			VALUES (1, ?, ?, ?, ?, ?)`, r.hex, r.flight, r.nm, r.time.Unix(), r.altitude); err != nil {
			return err
		}
	}
	return nil
}

// loadRecord restores the all-time farthest contact.
func (s *Store) loadRecord(ctx context.Context) error {
	var c contact
	var at int64
	err := s.db.QueryRowContext(ctx, "SELECT hex, flight, nm, time, altitude FROM record WHERE id = 1").
		Scan(&c.hex, &c.flight, &c.nm, &at, &c.altitude)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("load record: %w", err)
	}
	c.flight = aircraft.Callsign(c.flight)
	c.time = time.Unix(at, 0)
	s.record = &c
	return nil
}

// loadDay requires s.mu.
func (s *Store) loadDay(ctx context.Context, day string) (err error) {
	rows, err := s.db.QueryContext(ctx, "SELECT hex FROM seen WHERE day = ?", day)
	if err != nil {
		return fmt.Errorf("load day: %w", err)
	}
	seen := make(map[string]bool)
	for rows.Next() {
		var hex string
		if err := rows.Scan(&hex); err != nil {
			return errors.Join(fmt.Errorf("load day: %w", err), rows.Close())
		}
		seen[hex] = true
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return fmt.Errorf("load day: %w", err)
	}
	var best sql.NullFloat64
	err = s.db.QueryRowContext(ctx, "SELECT far_nm FROM days WHERE day = ?", day).Scan(&best)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("load day: %w", err)
	}
	// Not yet written entries of this day are part of it too.
	if p := s.pendingDays[day]; p != nil {
		for _, hex := range p.added {
			seen[hex] = true
		}
		if p.far != nil {
			best = sql.NullFloat64{Float64: max(best.Float64, p.far.nm), Valid: true}
		}
	}
	s.day, s.seen, s.best = day, seen, best.Float64
	return nil
}

// distance returns the range of a's position in nautical miles, to one decimal,
// if it qualifies for a record.
func (s *Store) distance(a aircraft.Aircraft) (float64, bool) {
	if s.opts.Location == nil || a.Lat == nil || a.Lon == nil || a.SeenPos == nil || *a.SeenPos > MaxPositionAge {
		return 0, false
	}
	nm := DistanceNM(*s.opts.Location, config.Location{Lat: *a.Lat, Lon: *a.Lon})
	if nm > MaxRangeNM {
		return 0, false
	}
	return math.Round(nm*10) / 10, true
}

// DistanceNM is the great-circle distance in nautical miles.
func DistanceNM(from, to config.Location) float64 {
	rad := func(deg float64) float64 { return deg * math.Pi / 180 }
	sinLat := math.Sin(rad(to.Lat-from.Lat) / 2)
	sinLon := math.Sin(rad(to.Lon-from.Lon) / 2)
	h := sinLat*sinLat + math.Cos(rad(from.Lat))*math.Cos(rad(to.Lat))*sinLon*sinLon
	return 2 * earthRadiusNM * math.Asin(math.Min(1, math.Sqrt(h)))
}
