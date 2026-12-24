package feed

import (
	"cmp"
	"slices"
	"time"

	"adsb-explorer/internal/aircraft"
)

const (
	// TrailMaxAge is the age beyond which trail points are dropped.
	TrailMaxAge = 10 * time.Minute
	// TrailMaxPoints caps the trail of one aircraft.
	TrailMaxPoints = 600
)

// Point is one trail position.
type Point struct {
	// T is the Unix time of the position in seconds.
	T   int64   `json:"t"`
	Lat float64 `json:"lat"`
	Lon float64 `json:"lon"`
	// Alt is in feet: nil when unknown, 0 on the ground.
	Alt *float64 `json:"alt,omitempty"`
	// Track is the reported direction over ground in whole degrees 0 to 359,
	// nil when unknown, on the ground or not current.
	Track *int `json:"track,omitempty"`
}

// Trails returns a copy of the current trails keyed by hex. It is never nil.
func (f *Feed) Trails() map[string][]Point {
	f.pruneTrails(f.clock())

	f.mu.Lock()
	defer f.mu.Unlock()
	out := make(map[string][]Point, len(f.trails))
	for hex, points := range f.trails {
		out[hex] = slices.Clone(points)
	}
	return out
}

// RestoreTrails puts back trails recorded before a restart. Call it before the
// first Poll. The usual age and length limits apply.
func (f *Feed) RestoreTrails(trails map[string][]Point) {
	f.mu.Lock()
	for hex, points := range trails {
		points = slices.Clone(points)
		slices.SortStableFunc(points, func(a, b Point) int { return cmp.Compare(a.T, b.T) })
		if len(points) > TrailMaxPoints {
			points = points[len(points)-TrailMaxPoints:]
		}
		f.trails[hex] = points
	}
	f.mu.Unlock()
	f.pruneTrails(f.clock())
}

// extendTrails adds a point for every aircraft whose position changed.
func (f *Feed) extendTrails(frameNow time.Time, list []aircraft.Aircraft) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, a := range list {
		if a.Lat == nil || a.Lon == nil {
			continue
		}
		points := f.trails[a.Hex]
		if n := len(points); n > 0 && points[n-1].Lat == *a.Lat && points[n-1].Lon == *a.Lon {
			continue
		}
		at := frameNow
		if a.SeenPos != nil {
			at = at.Add(-time.Duration(*a.SeenPos * float64(time.Second)))
		}
		p := Point{T: at.Unix(), Lat: *a.Lat, Lon: *a.Lon, Alt: a.Altitude, Track: a.CurrentTrack}
		if a.OnGround {
			p.Alt = new(float64)
		}
		points = append(points, p)
		if len(points) > TrailMaxPoints {
			points = slices.Delete(points, 0, len(points)-TrailMaxPoints)
		}
		f.trails[a.Hex] = points
	}
}

func (f *Feed) pruneTrails(now time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	oldest := now.Add(-TrailMaxAge).Unix()
	for hex, points := range f.trails {
		points = slices.DeleteFunc(points, func(p Point) bool { return p.T < oldest })
		if len(points) == 0 {
			delete(f.trails, hex)
			continue
		}
		f.trails[hex] = points
	}
}
