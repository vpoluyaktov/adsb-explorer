package history

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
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
}

// Report returns the all-time farthest contact, today and the latest days.
func (s *Store) Report(ctx context.Context) (Report, error) {
	today := s.opts.Clock().In(s.opts.TimeZone).Format(dayLayout)
	report := Report{Today: Day{Day: today}, Days: []Day{}}

	rows, err := s.db.QueryContext(ctx, "SELECT day, aircraft, far_nm FROM days ORDER BY day DESC LIMIT ?", reportDays)
	if err != nil {
		return Report{}, fmt.Errorf("read history: %w", err)
	}
	for rows.Next() {
		var d Day
		if err := rows.Scan(&d.Day, &d.Aircraft, &d.FarthestNM); err != nil {
			return Report{}, errors.Join(fmt.Errorf("read history: %w", err), rows.Close())
		}
		if d.Day == today {
			report.Today = d
		}
		report.Days = append(report.Days, d)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return Report{}, fmt.Errorf("read history: %w", err)
	}
	slices.Reverse(report.Days)

	var c Contact
	var at int64
	err = s.db.QueryRowContext(ctx, `SELECT far_hex, far_flight, far_nm, far_time, far_altitude FROM days
		WHERE far_nm IS NOT NULL ORDER BY far_nm DESC, far_time LIMIT 1`).Scan(&c.Hex, &c.Flight, &c.NM, &at, &c.Altitude)
	switch {
	case errors.Is(err, sql.ErrNoRows):
	case err != nil:
		return Report{}, fmt.Errorf("read history: %w", err)
	default:
		c.Time = time.Unix(at, 0).UTC()
		report.Farthest = &c
	}
	return report, nil
}
