package history_test

import (
	"context"
	"encoding/binary"
	"fmt"
	"testing"
	"time"

	"adsb-explorer/internal/feed"
)

// plainChunk is a format 1 chunk, as written before headings were stored.
func plainChunk(at int64, latE5, altFeet int64) []byte {
	b := binary.AppendVarint([]byte{1}, at)
	b = binary.AppendVarint(b, latE5)
	b = binary.AppendVarint(b, 0)
	return binary.AppendUvarint(b, uint64(altFeet*2)+1)
}

func TestOldAndNewChunksInOneFlight(t *testing.T) {
	t.Parallel()
	r := open(t)
	record := func(nm, alt float64, track *int) {
		a := north("a1", nm)
		a.Altitude, a.CurrentTrack = &alt, track
		r.record(a)
		r.flush()
		r.now = r.now.Add(10 * time.Second)
	}
	record(10, 1000, nil)
	raw(t, r.path, fmt.Sprintf("UPDATE track SET data = X'%x'", plainChunk(t0.Unix(), 16654, 1000)))
	record(11, 2000, ptr(0))
	record(12, 3000, nil)
	record(13, 4000, ptr(359))

	want := `[{"t":1767268800,"lat":0.16654,"lon":0,"alt":1000},` +
		`{"t":1767268810,"lat":0.18321,"lon":0,"alt":2000,"track":0},` +
		`{"t":1767268820,"lat":0.19987,"lon":0,"alt":3000},` +
		`{"t":1767268830,"lat":0.21652,"lon":0,"alt":4000,"track":359}]`
	flight, err := r.s.Flight(context.Background(), r.flights()[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	rounded := func(points []feed.Point) string {
		for i := range points {
			points[i].Lat = float64(int64(points[i].Lat*1e5+0.5)) / 1e5
		}
		return asJSON(t, points)
	}
	if got := rounded(flight.Track); got != want {
		t.Errorf("track %s\nwant  %s", got, want)
	}
	trails, err := r.s.RecentTrails(context.Background(), t0)
	if err != nil {
		t.Fatal(err)
	}
	restored := feed.New(nil, feed.Options{Clock: func() time.Time { return r.now }})
	restored.RestoreTrails(trails)
	if got := rounded(restored.Trails()["a1"]); got != want {
		t.Errorf("restored %s\nwant     %s", got, want)
	}
}

func TestDamagedHeadingIsAnError(t *testing.T) {
	t.Parallel()
	for name, tail := range map[string][]byte{"missing": {}, "cut off": {0x80}, "out of range": {0xe9, 0x02}} {
		r := open(t)
		r.record(north("a1", 10))
		r.flush()
		data := plainChunk(t0.Unix(), 16654, 1000)
		data[0] = 2
		raw(t, r.path, fmt.Sprintf("UPDATE track SET data = X'%x'", append(data, tail...)))
		if _, err := r.s.Track(context.Background(), r.flights()[0].ID); err == nil {
			t.Errorf("%s: want error", name)
		}
	}
}
