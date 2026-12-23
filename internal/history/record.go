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

// Run records snapshots until ctx is cancelled. Failures are logged once until
// recording works again.
func (s *Store) Run(ctx context.Context, updates <-chan feed.Snapshot) {
	for {
		select {
		case <-ctx.Done():
			return
		case snap := <-updates:
			err := s.Record(ctx, snap)
			if ctx.Err() != nil {
				return
			}
			s.noteResult(err)
		}
	}
}

func (s *Store) noteResult(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case err != nil && !s.failing:
		s.opts.Logger.Error("history not recorded", "error", err)
	case err == nil && s.failing:
		s.opts.Logger.Info("history recording again")
	}
	s.failing = err != nil
}

type contact struct {
	hex, flight string
	nm          float64
	time        time.Time
	altitude    *float64
}

// Record stores what is new in snap: aircraft first seen today and a new daily
// distance maximum. It writes nothing otherwise.
func (s *Store) Record(ctx context.Context, snap feed.Snapshot) error {
	if !snap.Decoder.OK || len(snap.Aircraft) == 0 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	day := snap.Now.In(s.opts.TimeZone).Format(dayLayout)
	if day != s.day {
		if err := s.loadDay(ctx, day); err != nil {
			return err
		}
	}

	var added []string
	var far *contact
	best := s.best
	for _, a := range snap.Aircraft {
		if !s.seen[a.Hex] {
			added = append(added, a.Hex)
		}
		if nm, ok := s.distance(a); ok && nm > best {
			best = nm
			far = &contact{hex: a.Hex, flight: a.Flight, nm: nm, time: snap.Now, altitude: a.Altitude}
			far.time = snap.Now.Add(-time.Duration(*a.SeenPos * float64(time.Second)))
			if a.OnGround {
				far.altitude = new(float64)
			}
		}
	}
	if len(added) == 0 && far == nil {
		return nil
	}

	err := inTx(ctx, s.db, func(tx *sql.Tx) error {
		for _, hex := range added {
			if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO seen (day, hex) VALUES (?, ?)", day, hex); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO days (day, aircraft)
			VALUES (?1, (SELECT COUNT(*) FROM seen WHERE day = ?1))
			ON CONFLICT (day) DO UPDATE SET aircraft = excluded.aircraft`, day); err != nil {
			return err
		}
		if far == nil {
			return nil
		}
		_, err := tx.ExecContext(ctx, `UPDATE days SET far_hex = ?, far_flight = ?, far_nm = ?, far_time = ?, far_altitude = ?
			WHERE day = ?`, far.hex, far.flight, far.nm, far.time.Unix(), far.altitude, day)
		return err
	})
	if err != nil {
		return fmt.Errorf("record history: %w", err)
	}
	for _, hex := range added {
		s.seen[hex] = true
	}
	s.best = best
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
