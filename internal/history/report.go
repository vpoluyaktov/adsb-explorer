package history

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"
)

// reportDays is the number of days with data in a report.
const reportDays = 30

// Contact is the farthest contact on record.
type Contact struct {
	Hex    string    `json:"hex"`
	Flight string    `json:"flight,omitempty"`
	NM     float64   `json:"nm"`
	Time   time.Time `json:"time"`
	// Altitude is in feet: nil when unknown, 0 on the ground.
	Altitude *float64 `json:"altitude,omitempty"`
	// FlightID is set when the flight of this contact is stored.
	FlightID *int64 `json:"flight_id,omitempty"`
}

// Day summarizes one calendar day.
type Day struct {
	Day        string   `json:"day"`
	Aircraft   int      `json:"aircraft"`
	FarthestNM *float64 `json:"farthest_nm,omitempty"`
}

// Report is the history sent to clients.
type Report struct {
	Farthest *Contact `json:"farthest"`
	Today    Day      `json:"today"`
	// Days is ascending and never nil.
	Days []Day `json:"days"`
	// Recording is false while history cannot be written.
	Recording bool `json:"recording"`
}

// Report returns the all-time farthest contact, today and the latest days,
// including what has not been written yet.
func (s *Store) Report(ctx context.Context) (Report, error) {
	// Holding mu keeps a flush from moving data between memory and database
	// halfway through.
	s.mu.Lock()
	defer s.mu.Unlock()

	today := s.opts.Clock().In(s.opts.TimeZone).Format(dayLayout)
	report := Report{Today: Day{Day: today}, Days: []Day{}, Recording: s.Recording()}

	rows, err := s.db.QueryContext(ctx, "SELECT day, aircraft, far_nm FROM days ORDER BY day DESC LIMIT ?", reportDays)
	if err != nil {
		return Report{}, fmt.Errorf("read history: %w", err)
	}
	days := make(map[string]Day)
	for rows.Next() {
		var d Day
		if err := rows.Scan(&d.Day, &d.Aircraft, &d.FarthestNM); err != nil {
			return Report{}, errors.Join(fmt.Errorf("read history: %w", err), rows.Close())
		}
		days[d.Day] = d
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return Report{}, fmt.Errorf("read history: %w", err)
	}
	for day, p := range s.pendingDays {
		d := days[day]
		d.Day, d.Aircraft = day, max(d.Aircraft, p.total)
		if p.far != nil {
			nm := p.far.nm
			d.FarthestNM = &nm
		}
		days[day] = d
	}
	for _, day := range slices.Sorted(maps.Keys(days)) {
		report.Days = append(report.Days, days[day])
	}
	report.Days = report.Days[max(len(report.Days)-reportDays, 0):]
	if d, ok := days[today]; ok {
		report.Today = d
	}

	if r := s.record; r != nil {
		c := &Contact{Hex: r.hex, Flight: r.flight, NM: r.nm, Time: time.Unix(r.time.Unix(), 0).UTC(), Altitude: r.altitude}
		// The position can be slightly older than the flight's first message,
		// and a flight in progress is saved only up to the last flush. An earlier
		// flight ended at least FlightGap before this one began.
		at := r.time.Unix()
		var id int64
		err := s.db.QueryRowContext(ctx, `SELECT id FROM flights WHERE hex = ? AND first <= ? AND last >= ?
			ORDER BY first DESC LIMIT 1`, r.hex, at+MaxPositionAge,
			at-int64(FlightGap/time.Second)+MaxPositionAge).Scan(&id)
		switch {
		case err == nil:
			c.FlightID = &id
		case !errors.Is(err, sql.ErrNoRows):
			return Report{}, fmt.Errorf("read history: %w", err)
		}
		report.Farthest = c
	}
	return report, nil
}
