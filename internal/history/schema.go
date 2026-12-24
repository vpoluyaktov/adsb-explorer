package history

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

const schemaVersion = 2

const schemaV1 = `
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
`

// Unknown altitudes and distances are stored as sentinels, not NULL, so that
// sorting and keyset paging can use plain indexes.
const (
	noAltitude = -1e9
	noDistance = -1
)

const schemaV2 = `
CREATE TABLE flights (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	hex TEXT NOT NULL,
	flight TEXT NOT NULL,
	call_key TEXT NOT NULL,
	first INTEGER NOT NULL,
	last INTEGER NOT NULL,
	min_alt REAL NOT NULL,
	max_alt REAL NOT NULL,
	min_nm REAL NOT NULL,
	max_nm REAL NOT NULL,
	max_nm_time INTEGER NOT NULL,
	emergency TEXT NOT NULL,
	points INTEGER NOT NULL
);
CREATE INDEX flights_first ON flights (first, id);
CREATE INDEX flights_last ON flights (last);
CREATE INDEX flights_duration ON flights (last - first);
CREATE INDEX flights_hex ON flights (hex, first);
CREATE INDEX flights_call ON flights (call_key);
CREATE INDEX flights_distance ON flights (max_nm, id);
CREATE INDEX flights_altitude ON flights (max_alt, id);
CREATE INDEX flights_emergency ON flights (first, id) WHERE emergency <> '';
CREATE TABLE track (
	flight_id INTEGER NOT NULL,
	seq INTEGER NOT NULL,
	data BLOB NOT NULL,
	PRIMARY KEY (flight_id, seq)
) WITHOUT ROWID;
ALTER TABLE aircraft_cache ADD COLUMN reg_key TEXT NOT NULL DEFAULT '';
CREATE INDEX aircraft_cache_reg ON aircraft_cache (reg_key);
-- The all-time farthest contact outlives the daily rows.
CREATE TABLE record (
	id INTEGER PRIMARY KEY CHECK (id = 1),
	hex TEXT NOT NULL,
	flight TEXT NOT NULL,
	nm REAL NOT NULL,
	time INTEGER NOT NULL,
	altitude REAL
);
INSERT INTO record (id, hex, flight, nm, time, altitude)
	SELECT 1, far_hex, COALESCE(far_flight, ''), far_nm, far_time, far_altitude FROM days
	WHERE far_nm IS NOT NULL ORDER BY far_nm DESC, far_time LIMIT 1;
`

// searchKey normalizes text for prefix search.
func searchKey(s string) string {
	return strings.ToUpper(strings.NewReplacer(" ", "", "-", "").Replace(s))
}

// cachedAircraft is the part of a cached lookup that history reads.
type cachedAircraft struct {
	Registration string `json:"registration"`
	ICAOType     string `json:"icao_type"`
}

// registrationKey returns the search key of a cache entry; empty data records
// an unknown aircraft.
func registrationKey(data []byte) (string, error) {
	if len(data) == 0 {
		return "", nil
	}
	var a cachedAircraft
	if err := json.Unmarshal(data, &a); err != nil {
		return "", fmt.Errorf("decode cached aircraft: %w", err)
	}
	return searchKey(a.Registration), nil
}

// migrate brings the database to schemaVersion in one transaction.
func (s *Store) migrate(ctx context.Context) error {
	var version int
	if err := s.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return fmt.Errorf("read schema version: %w", err)
	}
	if version == schemaVersion {
		return nil
	}
	if version != 0 && version != 1 {
		return fmt.Errorf("unsupported schema version %d", version)
	}
	err := inTx(ctx, s.db, func(tx *sql.Tx) error {
		if version == 0 {
			if _, err := tx.ExecContext(ctx, schemaV1); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, schemaV2); err != nil {
			return err
		}
		if err := s.indexRegistrations(ctx, tx); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", schemaVersion))
		return err
	})
	if err != nil {
		return fmt.Errorf("migrate from schema version %d: %w", version, err)
	}
	if version != 0 {
		s.opts.Logger.Info("history database migrated", "from", version, "to", schemaVersion)
	}
	return nil
}

func (s *Store) indexRegistrations(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, "SELECT hex, data FROM aircraft_cache")
	if err != nil {
		return err
	}
	keys := make(map[string]string)
	for rows.Next() {
		var hex string
		var data []byte
		if err := rows.Scan(&hex, &data); err != nil {
			return errors.Join(err, rows.Close())
		}
		key, err := registrationKey(data)
		if err != nil {
			// One damaged cache entry must not block the migration.
			s.opts.Logger.Warn("skip cached aircraft", "hex", hex, "error", err)
			continue
		}
		keys[hex] = key
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	for hex, key := range keys {
		if _, err := tx.ExecContext(ctx, "UPDATE aircraft_cache SET reg_key = ? WHERE hex = ?", key, hex); err != nil {
			return err
		}
	}
	return nil
}
