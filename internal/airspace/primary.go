package airspace

import (
	"cmp"
	"math"
)

// primaryRadiusNM is how far from the receiver the primary airport can be.
const primaryRadiusNM = 60

type candidate struct {
	index    int
	class    int // 0 in a class B surface area, 1 in class C, 2 otherwise
	length   float64
	distance float64
}

// primary is the index in airports of the one that matters most around the
// receiver, or -1. The lengths come from the runway ends, so that any map file
// will do.
func primary(airports []Airport, areas []Area, lat, lon float64) int {
	here := newPlane(lon, lat)
	best := candidate{index: -1}
	for i, a := range airports {
		x, y := here.xy(Point{a.Lon, a.Lat})
		c := candidate{index: i, class: 2, distance: math.Hypot(x, y)}
		if !a.Major || c.distance > primaryRadiusNM {
			continue
		}
		at := Point{a.Lon, a.Lat}
		for _, area := range areas {
			surface := area.Floor != nil && *area.Floor == 0 && area.FloorRef == "SFC"
			if !surface || area.Kind != "B" && area.Kind != "C" || !contains(area.Rings, at) {
				continue
			}
			if area.Kind == "B" {
				c.class = 0
			} else {
				c.class = min(c.class, 1)
			}
		}
		for _, r := range a.Runways {
			ex, ey := newPlane(r.Ends[0][0], r.Ends[0][1]).xy(r.Ends[1])
			c.length += math.Hypot(ex, ey)
		}
		if best.index < 0 || cmp.Or(cmp.Compare(c.class, best.class), cmp.Compare(best.length, c.length),
			cmp.Compare(c.distance, best.distance), cmp.Compare(a.ID, airports[best.index].ID)) < 0 {
			best = c
		}
	}
	return best.index
}
