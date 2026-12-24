package history

import (
	"math/rand/v2"
	"reflect"
	"testing"

	"adsb-explorer/internal/feed"
)

func TestTrackFormats(t *testing.T) {
	feet := 3850.0
	north, last := 0, 359
	points := []feed.Point{
		{T: 100, Lat: 10.5, Lon: 20.5, Alt: &feet, Track: &north},
		{T: 106, Lat: 10.6, Lon: 20.6, Track: &last},
		{T: 112, Lat: 10.7, Lon: 20.7, Alt: &feet},
	}
	got, err := decodeTrack(nil, encodeTrack(points))
	if err != nil || !reflect.DeepEqual(got, points) {
		t.Fatalf("%+v, %v", got, err)
	}
	// Format 1, as stored before: t 100, lat 1, lon 2, no altitude.
	old := []byte{1, 0xc8, 0x01, 0x02, 0x04, 0x00}
	mixed, err := decodeTrack(got, old)
	if err != nil || len(mixed) != 4 || mixed[3].T != 100 || mixed[3].Track != nil {
		t.Errorf("mixed: %+v, %v", mixed, err)
	}
	for name, data := range map[string][]byte{
		"track missing":      {2, 0xc8, 0x01, 0x02, 0x04, 0x00},
		"track out of range": {2, 0xc8, 0x01, 0x02, 0x04, 0x00, 0xe9, 0x02},
		"unknown format":     {3},
	} {
		if _, err := decodeTrack(nil, data); err == nil {
			t.Errorf("%s: want error", name)
		}
	}
}

// Logs the stored size, for a flight turning slowly with a point every 6 s.
func TestTrackSize(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	var points []feed.Point
	for i := range 1000 {
		feet := 30000 + float64(25*r.IntN(5))
		degrees := (i / 3) % 360
		points = append(points, feed.Point{
			T: 1767268800 + int64(6*i), Lat: 10 + float64(i)*0.01, Lon: 20 + float64(i)*0.012,
			Alt: &feet, Track: &degrees,
		})
	}
	with := len(encodeTrack(points))
	for i := range points {
		points[i].Track = nil
	}
	without := len(encodeTrack(points))
	t.Logf("bytes per point: %.2f with track, %.2f without it", float64(with)/1000, float64(without)/1000)
	if with > 12*len(points) {
		t.Errorf("%d bytes", with)
	}
}
