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
	"syscall"
	"time"

	_ "modernc.org/sqlite" // registers the "sqlite" driver

	"adsb-explorer/internal/config"
)

// FileName is the database file inside the data directory.
const FileName = "history.db"

// Options configures a Store. All fields are optional.
type Options struct {
	// Location is the receiver position; without it no distances are recorded.
	Location *config.Location
	Clock    func() time.Time
	// TimeZone defines calendar days; nil means local time.
	TimeZone *time.Location
	Logger   *slog.Logger
	// HistoryDays is how long flights are kept; 0 keeps them all.
	HistoryDays int
	// StatsDays is how long daily statistics are kept; 0 keeps them all.
	StatsDays int
	// FreeSpace returns the free bytes for the database; nil asks the system.
	FreeSpace func() (uint64, error)
}

// Store is the history database.
type Store struct {
	db   *sql.DB
	opts Options
	// held keeps a repair out while the store is open.
	held *os.File

	// mu guards the in-memory view of the current day and of the flights.
	mu            sync.Mutex
	day           string
	seen          map[string]bool
	best          float64
	record        *contact
	recordDirty   bool
	pendingDays   map[string]*pendingDay
	active        map[string]*flightState
	finished      []*flightState
	pendingPoints int
	lastFlush     time.Time
	lastPrune     time.Time

	statusMu sync.Mutex
	status   status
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
	if opts.FreeSpace == nil {
		opts.FreeSpace = freeSpace(path)
	}
	held, err := lock(path, syscall.LOCK_SH)
	if err != nil {
		return nil, err
	}
	store, err := open(ctx, path, opts)
	if err != nil {
		return nil, errors.Join(err, held.Close())
	}
	store.held = held
	return store, nil
}

func open(ctx context.Context, path string, opts Options) (*Store, error) {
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
	s := &Store{db: db, opts: opts, active: make(map[string]*flightState),
		pendingDays: make(map[string]*pendingDay), lastFlush: opts.Clock()}
	if err := s.migrate(ctx); err != nil {
		return nil, errors.Join(fmt.Errorf("open history: %w", err), db.Close())
	}
	if err := errors.Join(s.loadOpenFlights(ctx), s.loadRecord(ctx)); err != nil {
		return nil, errors.Join(fmt.Errorf("open history: %w", err), db.Close())
	}
	return s, nil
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

// Close writes what is still in memory and closes the database. It returns an
// error if data had to be dropped, for example during a low space pause.
func (s *Store) Close() error {
	err := s.Flush(context.Background())

	s.mu.Lock()
	flights, points, days := s.unwritten()
	record := s.recordDirty
	s.mu.Unlock()
	if flights > 0 || days > 0 || record {
		err = errors.Join(err, fmt.Errorf("history dropped unwritten data: %d flights, %d track points, %d days, new record: %t",
			flights, points, days, record))
	}
	return errors.Join(err, s.db.Close(), s.held.Close())
}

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
	key, err := registrationKey(data)
	if err != nil {
		return fmt.Errorf("save aircraft %s: %w", hex, err)
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO aircraft_cache (hex, data, fetched, reg_key) VALUES (?, ?, ?, ?)
		ON CONFLICT (hex) DO UPDATE SET data = excluded.data, fetched = excluded.fetched, reg_key = excluded.reg_key`,
		hex, data, fetched.Unix(), key)
	if err != nil {
		return fmt.Errorf("save aircraft %s: %w", hex, err)
	}
	return nil
}
