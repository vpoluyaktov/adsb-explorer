package airspace

import (
	"math"
	"slices"
)

const (
	nmPerDegree = 60.0
	// simplifyNM is the largest distance a simplified shape may leave the
	// original.
	simplifyNM = 0.02
)

// plane is a flat view around an origin, in nautical miles. It is accurate
// enough for distances of a few hundred miles.
type plane struct {
	lon, lat, scale float64
}

func newPlane(lon, lat float64) plane {
	return plane{lon: lon, lat: lat, scale: math.Cos(lat * math.Pi / 180)}
}

func (p plane) xy(q Point) (x, y float64) {
	// The shorter way round, for places near the date line.
	return math.Remainder(q[0]-p.lon, 360) * nmPerDegree * p.scale, (q[1] - p.lat) * nmPerDegree
}

func (p plane) point(x, y float64) Point {
	return Point{math.Remainder(p.lon+x/(nmPerDegree*p.scale), 360), p.lat + y/nmPerDegree}
}

// segmentDistance is the distance from (px, py) to the segment a-b.
func segmentDistance(px, py, ax, ay, bx, by float64) float64 {
	dx, dy := bx-ax, by-ay
	t := 0.0
	if d := dx*dx + dy*dy; d > 0 {
		t = min(max(((px-ax)*dx+(py-ay)*dy)/d, 0), 1)
	}
	return math.Hypot(px-ax-t*dx, py-ay-t*dy)
}

// lineWithin reports whether the line comes within radius of the origin.
func (p plane) lineWithin(line Line, radius float64) bool {
	var ax, ay float64
	for i, q := range line {
		x, y := p.xy(q)
		if i == 0 {
			ax, ay = x, y
		}
		if segmentDistance(0, 0, ax, ay, x, y) <= radius {
			return true
		}
		ax, ay = x, y
	}
	return false
}

// contains reports whether q is inside the rings, counting holes.
func contains(rings []Line, q Point) bool {
	p := newPlane(q[0], q[1])
	inside := false
	for _, ring := range rings {
		for i := 1; i < len(ring); i++ {
			ax, ay := p.xy(ring[i-1])
			bx, by := p.xy(ring[i])
			if (ay > 0) != (by > 0) && ax+(bx-ax)*(-ay)/(by-ay) > 0 {
				inside = !inside
			}
		}
	}
	return inside
}

// simplify drops points that are within simplifyNM of the simplified shape
// (Douglas-Peucker). Ends are kept.
func simplify(line Line) Line {
	if len(line) < 3 {
		return line
	}
	p := newPlane(line[0][0], line[0][1])
	xs, ys := make([]float64, len(line)), make([]float64, len(line))
	for i, q := range line {
		xs[i], ys[i] = p.xy(q)
	}
	keep := make([]bool, len(line))
	keep[0], keep[len(line)-1] = true, true
	stack := [][2]int{{0, len(line) - 1}}
	for len(stack) > 0 {
		a, b := stack[len(stack)-1][0], stack[len(stack)-1][1]
		stack = stack[:len(stack)-1]
		far, at := 0.0, 0
		for i := a + 1; i < b; i++ {
			if d := segmentDistance(xs[i], ys[i], xs[a], ys[a], xs[b], ys[b]); d > far {
				far, at = d, i
			}
		}
		if far > simplifyNM {
			keep[at] = true
			stack = append(stack, [2]int{a, at}, [2]int{at, b})
		}
	}
	out := make(Line, 0, len(line))
	for i, q := range line {
		if keep[i] {
			out = append(out, q)
		}
	}
	return slices.Clip(out)
}

// simplifyRing simplifies a closed ring, which stays one: a ring too small to
// keep three corners is returned as it was.
func simplifyRing(ring Line) Line {
	if out := simplify(ring); len(out) >= 4 {
		return out
	}
	return ring
}

// centerLine finds the middle line of a runway outline: that of the smallest
// rectangle around it which has a side along one of its edges.
func centerLine(outline Line) (ends [2]Point, ok bool) {
	if len(outline) < 3 {
		return ends, false
	}
	p := newPlane(outline[0][0], outline[0][1])
	best := math.Inf(1)
	for i := 1; i < len(outline); i++ {
		ax, ay := p.xy(outline[i-1])
		bx, by := p.xy(outline[i])
		length := math.Hypot(bx-ax, by-ay)
		if length == 0 {
			continue
		}
		ux, uy := (bx-ax)/length, (by-ay)/length
		lowU, highU := math.Inf(1), math.Inf(-1)
		lowV, highV := math.Inf(1), math.Inf(-1)
		for _, q := range outline {
			x, y := p.xy(q)
			u, v := x*ux+y*uy, y*ux-x*uy
			lowU, highU = min(lowU, u), max(highU, u)
			lowV, highV = min(lowV, v), max(highV, v)
		}
		area := (highU - lowU) * (highV - lowV)
		if area >= best {
			continue
		}
		best = area
		at := func(u, v float64) Point { return p.point(u*ux-v*uy, u*uy+v*ux) }
		if highU-lowU >= highV-lowV {
			ends = [2]Point{at(lowU, (lowV+highV)/2), at(highU, (lowV+highV)/2)}
		} else {
			ends = [2]Point{at((lowU+highU)/2, lowV), at((lowU+highU)/2, highV)}
		}
		ok = true
	}
	return ends, ok
}

// heading is the true direction from a to b in degrees.
func heading(a, b Point) float64 {
	x, y := newPlane(a[0], a[1]).xy(b)
	return math.Mod(math.Atan2(x, y)*180/math.Pi+360, 360)
}
