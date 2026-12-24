package modes

import (
	"fmt"
	"math"
)

// identity reads the 13 bits of a squawk, ordered C1 A1 C2 A2 C4 A4 X B1 D1 B2
// D2 B4 D4, as the four octal digits A B C D.
func identity(v uint64) (a, b, c, d uint64) {
	bit := func(i int) uint64 { return v >> (12 - i) & 1 }
	a = bit(5)<<2 | bit(3)<<1 | bit(1)
	b = bit(11)<<2 | bit(9)<<1 | bit(7)
	c = bit(4)<<2 | bit(2)<<1 | bit(0)
	d = bit(12)<<2 | bit(10)<<1 | bit(8)
	return a, b, c, d
}

func squawk(v uint64) string {
	a, b, c, d := identity(v)
	return fmt.Sprintf("%d%d%d%d", a, b, c, d)
}

// squawkEmergency names the emergency a squawk declares.
func squawkEmergency(code string) string {
	return map[string]string{"7500": "hijack", "7600": "radio_failure", "7700": "general"}[code]
}

func gray(v uint64) uint64 {
	for s := v >> 1; s != 0; s >>= 1 {
		v ^= s
	}
	return v
}

// gillham reads a Mode C coded altitude in feet.
func gillham(v uint64) (int, bool) {
	a, b, c, d := identity(v)
	hundreds := gray(c&1<<2 | c&2 | c>>2)
	// C holds C4 C2 C1 from the top; the code is read as C1 C2 C4.
	if hundreds == 0 || hundreds == 5 || hundreds == 6 {
		return 0, false
	}
	if hundreds == 7 {
		hundreds = 5
	}
	// D2 D4 A1 A2 A4 B1 B2 B4
	five := gray(d&2<<6 | d&4<<4 | a&1<<5 | a&2<<3 | a&4<<1 | b&1<<2 | b&2 | b>>2)
	if five%2 == 1 {
		hundreds = 6 - hundreds
	}
	return int(five*500+hundreds*100) - 1300, true
}

// altitude13 reads the altitude of a surveillance reply.
func altitude13(v uint64) (feet int, ok bool) {
	const m, q = 1 << 6, 1 << 4
	switch {
	case v == 0:
		return 0, false
	case v&m != 0:
		// Metres, which is not used in practice.
		return int(math.Round(float64(v>>7<<6|v&63) * 3.28084)), true
	case v&q != 0:
		n := v>>7<<5 | v>>5&1<<4 | v&15
		return int(n)*25 - 1000, true
	}
	return gillham(v)
}

// altitude12 reads the altitude of an airborne position, which lacks the M bit.
func altitude12(v uint64) (feet int, ok bool) {
	if v == 0 {
		return 0, false
	}
	return altitude13(v>>6<<7 | v&63)
}

// NL is the number of longitude zones at a latitude.
func NL(lat float64) int {
	switch a := math.Abs(lat); {
	case a == 0:
		return 59
	case a == 87:
		return 2
	case a > 87:
		return 1
	}
	c := math.Cos(math.Pi / 180 * math.Abs(lat))
	return int(math.Floor(2 * math.Pi / math.Acos(1-(1-math.Cos(math.Pi/30))/(c*c))))
}

func mod(a, b float64) float64 { return a - b*math.Floor(a/b) }

// localCPR resolves a compact position near ref. span is 360 degrees for
// airborne and 90 for surface positions.
func localCPR(latCPR, lonCPR uint64, odd int, ref Position, span float64) (lat, lon float64) {
	y, x := float64(latCPR)/131072, float64(lonCPR)/131072
	dlat := span / float64(60-odd)
	j := math.Floor(ref.Lat/dlat) + math.Floor(mod(ref.Lat, dlat)/dlat-y+0.5)
	lat = dlat * (j + y)
	dlon := span / float64(max(NL(lat)-odd, 1))
	m := math.Floor(ref.Lon/dlon) + math.Floor(mod(ref.Lon, dlon)/dlon-x+0.5)
	return lat, math.Remainder(dlon*(m+x), 360)
}

func distanceNM(a Position, lat, lon float64) float64 {
	rad := math.Pi / 180
	h := math.Pow(math.Sin((lat-a.Lat)*rad/2), 2) +
		math.Cos(a.Lat*rad)*math.Cos(lat*rad)*math.Pow(math.Sin((lon-a.Lon)*rad/2), 2)
	return 2 * 3440.065 * math.Asin(math.Min(1, math.Sqrt(h)))
}
