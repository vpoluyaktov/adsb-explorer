package online

import (
	"math"
	"slices"
	"time"

	"adsb-explorer/internal/feed"
)

// shownTrailAge is how much of a trail is served for an aircraft without an own
// trail. All of them are kept for feed.TrailMaxAge, as own trails are, which at
// one point in 10 s is far below feed.TrailMaxPoints.
const shownTrailAge = 3 * time.Minute

// maxTrails bounds the memory should the service report absurd numbers.
const maxTrails = 5000

// extendTrails adds a point for every aircraft whose position changed. The
// trails are apart from those of the own feed. It requires s.mu.
func (s *Service) extendTrails(now time.Time) {
	s.pruneTrails(now)
	for _, a := range s.list {
		points := s.trails[a.Hex]
		at := now.Add(-time.Duration(a.SeenPos * float64(time.Second))).Unix()
		if n := len(points); n > 0 {
			// The service may repeat an old position: time only moves on.
			if last := points[n-1]; at <= last.T || last.Lat == a.Lat && last.Lon == a.Lon {
				continue
			}
		} else if len(s.trails) >= maxTrails {
			continue
		}
		p := feed.Point{T: at, Lat: a.Lat, Lon: a.Lon, Alt: a.Altitude}
		if a.Track != nil {
			heading := int(math.Round(*a.Track)) % 360
			p.Track = &heading
		}
		points = append(points, p)
		if len(points) > feed.TrailMaxPoints {
			points = slices.Delete(points, 0, len(points)-feed.TrailMaxPoints)
		}
		s.trails[a.Hex] = points
	}
}

// pruneTrails requires s.mu.
func (s *Service) pruneTrails(now time.Time) {
	for hex, points := range s.trails {
		switch keep := since(points, now.Add(-feed.TrailMaxAge)); {
		case keep == len(points):
			delete(s.trails, hex)
		case keep > 0:
			s.trails[hex] = slices.Delete(points, 0, keep)
		}
	}
}

// since is the index of the first point not older than oldest; the points are
// in order of time.
func since(points []feed.Point, oldest time.Time) int {
	if i := slices.IndexFunc(points, func(p feed.Point) bool { return p.T >= oldest.Unix() }); i >= 0 {
		return i
	}
	return len(points)
}

// Trails returns the trails of the aircraft in the last list, keyed by hex: the
// last shownTrailAge, or all that is kept for the aircraft in long, those with
// an own trail. It is never nil and never causes a request to the service.
func (s *Service) Trails(long map[string]bool) map[string][]feed.Point {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.opts.Clock()
	s.pruneTrails(now)
	out := make(map[string][]feed.Point, len(s.list))
	for _, a := range s.list {
		points := s.trails[a.Hex]
		if !long[a.Hex] {
			points = points[since(points, now.Add(-shownTrailAge)):]
		}
		if len(points) > 0 {
			out[a.Hex] = slices.Clone(points)
		}
	}
	return out
}
