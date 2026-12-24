package history

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"time"

	"adsb-explorer/internal/feed"
)

const (
	// coordScale stores coordinates to about one metre.
	coordScale = 1e5
	// The first byte of every chunk is its format, so that formats can be added
	// beside stored ones without a migration. Format 2 adds the track.
	trackFormatPlain = 1
	trackFormat      = 2
)

// encodeTrack packs points as varint deltas after the format byte. Each chunk
// decodes on its own.
// The altitude field is 0 when unknown, otherwise 1 + the zigzag delta to the
// previous known altitude in feet. The track field is 0 when unknown, otherwise
// 1 + degrees.
func encodeTrack(points []feed.Point) []byte {
	out := append(make([]byte, 0, 8*len(points)+8), trackFormat)
	var t, lat, lon, alt int64
	for _, p := range points {
		nt := p.T
		nlat, nlon := int64(math.Round(p.Lat*coordScale)), int64(math.Round(p.Lon*coordScale))
		out = binary.AppendVarint(out, nt-t)
		out = binary.AppendVarint(out, nlat-lat)
		out = binary.AppendVarint(out, nlon-lon)
		t, lat, lon = nt, nlat, nlon
		if p.Alt == nil {
			out = binary.AppendUvarint(out, 0)
		} else {
			na := int64(math.Round(*p.Alt))
			d := na - alt
			out = binary.AppendUvarint(out, uint64((d<<1)^(d>>63))+1)
			alt = na
		}
		if p.Track == nil {
			out = binary.AppendUvarint(out, 0)
		} else {
			out = binary.AppendUvarint(out, uint64(*p.Track)+1)
		}
	}
	return out
}

var errBadTrack = errors.New("damaged track data")

// decodeTrack appends the points of one chunk to points.
func decodeTrack(points []feed.Point, data []byte) ([]feed.Point, error) {
	if len(data) == 0 {
		return nil, errBadTrack
	}
	format := data[0]
	if format != trackFormatPlain && format != trackFormat {
		return nil, fmt.Errorf("unsupported track format %d", format)
	}
	data = data[1:]
	var t, lat, lon, alt int64
	for len(data) > 0 {
		for _, field := range []*int64{&t, &lat, &lon} {
			d, n := binary.Varint(data)
			if n <= 0 {
				return nil, errBadTrack
			}
			*field += d
			data = data[n:]
		}
		a, n := binary.Uvarint(data)
		if n <= 0 {
			return nil, errBadTrack
		}
		data = data[n:]
		p := feed.Point{T: t, Lat: float64(lat) / coordScale, Lon: float64(lon) / coordScale}
		if a > 0 {
			z := a - 1
			alt += int64(z>>1) ^ -int64(z&1)
			feet := float64(alt)
			p.Alt = &feet
		}
		if format == trackFormat {
			v, n := binary.Uvarint(data)
			if n <= 0 || v > 360 {
				return nil, errBadTrack
			}
			data = data[n:]
			if v > 0 {
				degrees := int(v) - 1
				p.Track = &degrees
			}
		}
		points = append(points, p)
	}
	return points, nil
}

// RecentTrails returns the written track points since the given time, keyed by
// hex and oldest first, to restore the live trails after a restart. Unreadable
// chunks are left out and reported in the error, beside the other points.
func (s *Store) RecentTrails(ctx context.Context, since time.Time) (trails map[string][]feed.Point, err error) {
	rows, err := s.db.QueryContext(ctx, `SELECT f.hex, t.data FROM flights f JOIN track t ON t.flight_id = f.id
		WHERE f.last >= ? ORDER BY f.id, t.seq`, since.Unix())
	if err != nil {
		return nil, fmt.Errorf("read recent trails: %w", err)
	}
	defer func() {
		if cerr := rows.Close(); cerr != nil && err == nil {
			err = fmt.Errorf("read recent trails: %w", cerr)
		}
	}()
	trails = make(map[string][]feed.Point)
	var unreadable []error
	for rows.Next() {
		var hex string
		var data []byte
		if err := rows.Scan(&hex, &data); err != nil {
			return nil, fmt.Errorf("read recent trails: %w", err)
		}
		points, err := decodeTrack(nil, data)
		if err != nil {
			unreadable = append(unreadable, fmt.Errorf("read trail of %s: %w", hex, err))
			continue
		}
		for _, p := range points {
			if p.T >= since.Unix() {
				trails[hex] = append(trails[hex], p)
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read recent trails: %w", err)
	}
	return trails, errors.Join(unreadable...)
}

// Track returns the written track of a flight, oldest point first. It is never
// nil.
func (s *Store) Track(ctx context.Context, id int64) (points []feed.Point, err error) {
	rows, err := s.db.QueryContext(ctx, "SELECT data FROM track WHERE flight_id = ? ORDER BY seq", id)
	if err != nil {
		return nil, fmt.Errorf("read track: %w", err)
	}
	defer func() {
		if cerr := rows.Close(); cerr != nil && err == nil {
			err = fmt.Errorf("read track: %w", cerr)
		}
	}()
	points = []feed.Point{}
	for rows.Next() {
		var data []byte
		if err := rows.Scan(&data); err != nil {
			return nil, fmt.Errorf("read track: %w", err)
		}
		if points, err = decodeTrack(points, data); err != nil {
			return nil, fmt.Errorf("read track %d: %w", id, err)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read track: %w", err)
	}
	return points, nil
}
