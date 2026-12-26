package online

import (
	"math"
	"slices"
	"time"

	"adsb-explorer/internal/feed"
)

// trailMaxAge is shorter than for own trails, which keep feed.TrailMaxAge.
const trailMaxAge = 3 * time.Minute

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
	oldest := now.Add(-trailMaxAge).Unix()
	for hex, points := range s.trails {
		// The points are in order of time.
		keep := slices.IndexFunc(points, func(p feed.Point) bool { return p.T >= oldest })
		switch {
		case keep < 0:
			delete(s.trails, hex)
		case keep > 0:
			s.trails[hex] = slices.Delete(points, 0, keep)
		}
	}
}

// Trails returns the trails of the aircraft in the last list, keyed by hex. It
// is never nil and never causes a request to the service.
func (s *Service) Trails() map[string][]feed.Point {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneTrails(s.opts.Clock())
	out := make(map[string][]feed.Point, len(s.list))
	for _, a := range s.list {
		if points, ok := s.trails[a.Hex]; ok {
			out[a.Hex] = slices.Clone(points)
		}
	}
	return out
}
