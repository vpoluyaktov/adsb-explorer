package history

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// Repair describes what was changed for one flight. Altitudes are in feet; nil
// means the flight had none.
type Repair struct {
	ID                             int64
	Hex                            string
	OldMin, OldMax, NewMin, NewMax *float64
}

// RepairAltitudes recalculates the lowest and highest altitude of stored flights
// from their tracks. It refuses while the database is in use, and for any id it
// cannot repair, before anything changes. A complete copy of the database is
// written beside it first; its path is returned.
func RepairAltitudes(ctx context.Context, path string, ids []int64, now time.Time) (repairs []Repair, backup string, err error) {
	if _, err := os.Stat(path); err != nil {
		return nil, "", fmt.Errorf("open history: %w", err)
	}
	held, err := lock(path, syscall.LOCK_EX|syscall.LOCK_NB)
	if err != nil {
		return nil, "", err
	}
	defer func() { err = errors.Join(err, held.Close()) }()

	dsn := "file:" + (&url.URL{Path: path}).EscapedPath() +
		"?mode=rw&_pragma=busy_timeout(1000)&_pragma=synchronous(FULL)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, "", fmt.Errorf("open history: %w", err)
	}
	db.SetMaxOpenConns(1)
	defer func() { err = errors.Join(err, db.Close()) }()

	var version int
	if err := db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return nil, "", fmt.Errorf("read history: %w", err)
	}
	if version != schemaVersion {
		return nil, "", fmt.Errorf("history has schema version %d, not %d; start this version of the app once first", version, schemaVersion)
	}

	for _, id := range ids {
		r, err := recalculate(ctx, db, id, now)
		if err != nil {
			return nil, "", fmt.Errorf("flight %d: %w", id, err)
		}
		repairs = append(repairs, r)
	}

	backup, err = copyDatabase(ctx, db, filepath.Dir(path), now)
	if err != nil {
		return nil, "", fmt.Errorf("back up history, nothing was changed: %w", err)
	}
	err = inTx(ctx, db, func(tx *sql.Tx) error {
		for _, r := range repairs {
			if _, err := tx.ExecContext(ctx, "UPDATE flights SET min_alt = ?, max_alt = ? WHERE id = ?",
				*r.NewMin, *r.NewMax, r.ID); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, backup, fmt.Errorf("repair history: %w", err)
	}
	return repairs, backup, nil
}

func recalculate(ctx context.Context, db *sql.DB, id int64, now time.Time) (Repair, error) {
	r := Repair{ID: id}
	var last int64
	var oldMin, oldMax float64
	err := db.QueryRowContext(ctx, "SELECT hex, last, min_alt, max_alt FROM flights WHERE id = ?", id).
		Scan(&r.Hex, &last, &oldMin, &oldMax)
	if errors.Is(err, sql.ErrNoRows) {
		return r, ErrNotFound
	}
	if err != nil {
		return r, fmt.Errorf("read: %w", err)
	}
	if now.Unix()-last <= int64(FlightGap/time.Second) {
		return r, errors.New("still being recorded; try again 30 minutes after it was last heard")
	}
	rows, err := db.QueryContext(ctx, "SELECT data FROM track WHERE flight_id = ? ORDER BY seq", id)
	if err != nil {
		return r, fmt.Errorf("read track: %w", err)
	}
	f := newFlight(r.Hex, 0)
	for rows.Next() {
		var data []byte
		if err := rows.Scan(&data); err != nil {
			return r, errors.Join(fmt.Errorf("read track: %w", err), rows.Close())
		}
		points, err := decodeTrack(nil, data)
		if err != nil {
			return r, errors.Join(fmt.Errorf("read track: %w", err), rows.Close())
		}
		for _, p := range points {
			if p.Alt != nil {
				f.observeAltitude(*p.Alt, p.T)
			}
		}
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return r, fmt.Errorf("read track: %w", err)
	}
	if f.minAlt == noAltitude {
		return r, errors.New("no altitudes in its track")
	}
	r.OldMin, r.OldMax = known(oldMin, noAltitude), known(oldMax, noAltitude)
	r.NewMin, r.NewMax = &f.minAlt, &f.maxAlt
	return r, nil
}

// copyDatabase writes a complete copy into dir and never overwrites a file.
func copyDatabase(ctx context.Context, db *sql.DB, dir string, now time.Time) (string, error) {
	path := filepath.Join(dir, "history-before-repair-"+now.UTC().Format("20060102T150405Z")+".db")
	if _, err := os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("%s: %w", path, errors.Join(fs.ErrExist, err))
	}
	// A failed copy is removed: the file did not exist before.
	discard := func(err error) (string, error) {
		if rerr := os.Remove(path); rerr != nil && !errors.Is(rerr, fs.ErrNotExist) {
			err = errors.Join(err, rerr)
		}
		return "", err
	}
	if _, err := db.ExecContext(ctx, "VACUUM INTO ?", path); err != nil {
		return discard(err)
	}
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return discard(err)
	}
	if err := errors.Join(f.Chmod(0o600), f.Sync(), f.Close()); err != nil {
		return discard(err)
	}
	return path, nil
}
