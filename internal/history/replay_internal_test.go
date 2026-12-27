package history

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"adsb-explorer/internal/feed"
)

func TestReplayRefusesTooManyPoints(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, filepath.Join(t.TempDir(), FileName), Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	points := make([]feed.Point, maxReplayPoints+1)
	for i := range points {
		points[i] = feed.Point{T: int64(i + 1000), Lat: 10, Lon: 20}
	}
	err = inTx(ctx, s.db, func(tx *sql.Tx) error {
		_, err := writeFlight(ctx, tx, &flightState{hex: "abc123", first: 1000, last: int64(len(points) + 1000), pending: points})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Replay(ctx, time.Unix(0, 0), time.Unix(int64(len(points)+2000), 0)); !errors.Is(err, ErrTooLarge) {
		t.Errorf("%v", err)
	}
}
