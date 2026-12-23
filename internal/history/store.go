// Package history persists daily reception statistics and the aircraft lookup
// cache in SQLite.
package history

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"sync"
	"time"

	_ "modernc.org/sqlite" // registers the "sqlite" driver

	"adsb-explorer/internal/config"
)

// FileName is the database file inside the data directory.
const FileName = "history.db"

const schemaVersion = 1

const schema = `
CREATE TABLE seen (
	day TEXT NOT NULL,
	hex TEXT NOT NULL,
	PRIMARY KEY (day, hex)
) WITHOUT ROWID;
CREATE TABLE days (
	day TEXT PRIMARY KEY,
	aircraft INTEGER NOT NULL,
	far_hex TEXT,
	far_flight TEXT,
	far_nm REAL,
	far_time INTEGER,
	far_altitude REAL
);
CREATE TABLE aircraft_cache (
	hex TEXT PRIMARY KEY,
	data BLOB NOT NULL,
	fetched INTEGER NOT NULL
);
PRAGMA user_version = 1;
`

// Options configures a Store. All fields are optional.
type Options struct {
	// Location is the receiver position; without it no distances are recorded.
	Location *config.Location
	Clock    func() time.Time
	// TimeZone defines calendar days; nil means local time.
	TimeZone *time.Location
	Logger   *slog.Logger
}

// Store is the history database.
type Store struct {
	db   *sql.DB
	opts Options

	// mu guards the in-memory view of the current day.
	mu      sync.Mutex
	day     string
	seen    map[string]bool
	best    float64
	failing bool
}

// Open opens or creates the database at path with mode 0600.
func Open(ctx context.Context, path string, opts Options) (*Store, error) {
	if opts.Clock == nil {
		opts.Clock = time.Now
	}
	if opts.TimeZone == nil {
		opts.TimeZone = time.Local
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	if err := createPrivate(path); err != nil {
		return nil, err
	}
	// A rollback journal, not WAL, keeps every commit in the one database file,
	// which is what backups copy.
	dsn := "file:" + (&url.URL{Path: path}).EscapedPath() +
		"?_pragma=busy_timeout(5000)&_pragma=journal_mode(DELETE)&_pragma=synchronous(FULL)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open history: %w", err)
	}
	db.SetMaxOpenConns(1)
	if err := migrate(ctx, db); err != nil {
		return nil, errors.Join(fmt.Errorf("open history: %w", err), db.Close())
	}
	return &Store{db: db, opts: opts}, nil
}

func createPrivate(path string) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return fmt.Errorf("create history: %w", err)
	}
	if err := errors.Join(f.Chmod(0o600), f.Close()); err != nil {
		return fmt.Errorf("restrict history: %w", err)
	}
	return nil
}

func migrate(ctx context.Context, db *sql.DB) (err error) {
	var version int
	if err := db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return fmt.Errorf("read schema version: %w", err)
	}
	switch version {
	case schemaVersion:
		return nil
	case 0:
		return inTx(ctx, db, func(tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, schema)
			return err
		})
	default:
		return fmt.Errorf("unsupported schema version %d", version)
	}
}

func inTx(ctx context.Context, db *sql.DB, fn func(*sql.Tx) error) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		return errors.Join(err, tx.Rollback())
	}
	return tx.Commit()
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

// LoadAircraft returns a cached lookup.
func (s *Store) LoadAircraft(ctx context.Context, hex string) ([]byte, time.Time, bool, error) {
	var data []byte
	var fetched int64
	err := s.db.QueryRowContext(ctx, "SELECT data, fetched FROM aircraft_cache WHERE hex = ?", hex).Scan(&data, &fetched)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, time.Time{}, false, nil
	}
	if err != nil {
		return nil, time.Time{}, false, fmt.Errorf("load aircraft %s: %w", hex, err)
	}
	return data, time.Unix(fetched, 0), true, nil
}

// SaveAircraft caches a lookup.
func (s *Store) SaveAircraft(ctx context.Context, hex string, data []byte, fetched time.Time) error {
	if data == nil {
		data = []byte{}
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO aircraft_cache (hex, data, fetched) VALUES (?, ?, ?)
		ON CONFLICT (hex) DO UPDATE SET data = excluded.data, fetched = excluded.fetched`,
		hex, data, fetched.Unix())
	if err != nil {
		return fmt.Errorf("save aircraft %s: %w", hex, err)
	}
	return nil
}
