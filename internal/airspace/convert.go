package airspace

import (
	"encoding/json"
	"errors"
	"math"
	"slices"
	"strconv"
	"strings"
)

// attributes are the fields of a record. Numbers come as numbers or strings,
// depending on the layer.
type attributes map[string]any

func (a attributes) text(name string) string {
	switch v := a[name].(type) {
	case string:
		return strings.TrimSpace(v)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case json.Number:
		return v.String()
	}
	return ""
}

func (a attributes) number(name string) (float64, bool) {
	v, err := strconv.ParseFloat(a.text(name), 64)
	return v, err == nil && !math.IsNaN(v) && !math.IsInf(v, 0)
}

// altitude reads one limit of an area. prefix is UPPER or LOWER. The FAA's
// placeholders, such as -9998, mean unknown.
func (a attributes) altitude(prefix string) (feet *float64, ref string) {
	code := a.text(prefix + "_CODE")
	if code == "UNLTD" {
		return nil, "UNL"
	}
	v, ok := a.number(prefix + "_VAL")
	if !ok || v <= -9000 || v >= 99999 || v == 9999 && code == "" {
		return nil, ""
	}
	switch unit := a.text(prefix + "_UOM"); {
	case unit == "FL":
		v *= 100
		return &v, "STD"
	case unit == "FT" && (code == "SFC" || code == "MSL" || code == "STD"):
		return &v, code
	}
	return nil, ""
}

type layer struct {
	name, where, fields string
	// page is the service's largest page for the layer.
	page       int
	generalize bool
	add        func(feature)
}

type runwayRecord struct {
	name   string
	length float64
	ends   [2]Point
}

type airportRecord struct {
	Airport
	key      string
	approach bool
}

type segment struct {
	id   string
	low  bool
	line Line
}

// converter filters the records into what the map keeps.
type converter struct {
	d        data
	airports []airportRecord
	runways  map[string][]runwayRecord
	segments []segment
}

func newConverter() *converter { return &converter{runways: make(map[string][]runwayRecord)} }

var altitudeFields = "UPPER_VAL,UPPER_UOM,UPPER_CODE,LOWER_VAL,LOWER_UOM,LOWER_CODE"

func (c *converter) layers() []layer {
	return []layer{
		{
			name: "Class_Airspace",
			where: "LOCAL_TYPE IN ('CLASS_B','CLASS_C','CLASS_D','CLASS_E2','CLASS_E3','CLASS_E4') " +
				"OR TYPE_CODE='MODE-C'",
			fields: "NAME,CLASS,TYPE_CODE," + altitudeFields, page: 2000, generalize: true,
			add: func(f feature) {
				kind := f.Attributes.text("CLASS")
				if f.Attributes.text("TYPE_CODE") == "MODE-C" {
					kind = "MODE-C"
				}
				c.area(kind, f)
			},
		},
		{
			name: "Special_Use_Airspace", where: "TYPE_CODE IN ('R','P','MOA','W','A')",
			fields: "NAME,TYPE_CODE," + altitudeFields, page: 2000, generalize: true,
			add: func(f feature) { c.area(f.Attributes.text("TYPE_CODE"), f) },
		},
		{
			// The low boundaries of the centers; the high ones nearly repeat them.
			name: "Boundary_Airspace", where: "LOCAL_TYPE='ARTCC_L' OR TYPE_CODE='NSA'",
			fields: "NAME,TYPE_CODE," + altitudeFields, page: 2000, generalize: true,
			add: func(f feature) { c.area(f.Attributes.text("TYPE_CODE"), f) },
		},
		{
			name: "US_Airport", where: "1=1",
			fields: "GLOBAL_ID,IDENT,ICAO_ID,NAME,ELEVATION,TYPE_CODE,OPERSTATUS,IAPEXISTS", page: 1000,
			add: c.airport,
		},
		{name: "Runways", where: "1=1", fields: "AIRPORT_ID,DESIGNATOR,LENGTH", page: 2000, add: c.runway},
		{
			// NRS grid points and computer navigation fixes would only clutter.
			name: "DesignatedPoints", where: "TYPE_CODE NOT IN ('NRS','CNF')",
			fields: "IDENT,MAGVAR", page: 1000, add: c.fix,
		},
		{name: "NAVAIDSystem", where: "1=1", fields: "IDENT,TYPE_CODE,STATUS", page: 1000, add: c.navaid},
		{name: "ATS_Route", where: "1=1", fields: "IDENT,LEVEL_", page: 2000, generalize: true, add: c.airway},
	}
}

func (c *converter) area(kind string, f feature) {
	if kind == "NSA" || kind == "ARTCC" || slices.Contains([]string{"B", "C", "D", "E", "MODE-C", "R", "P", "MOA", "W", "A"}, kind) {
		area := Area{Kind: kind, Name: f.Attributes.text("NAME")}
		area.Floor, area.FloorRef = f.Attributes.altitude("LOWER")
		area.Ceiling, area.CeilingRef = f.Attributes.altitude("UPPER")
		for _, ring := range f.Geometry.Rings {
			if len(ring) >= 4 {
				area.Rings = append(area.Rings, simplifyRing(ring))
			}
		}
		if len(area.Rings) > 0 {
			c.d.Areas = append(c.d.Areas, area)
		}
	}
}

func position(f feature) (Point, bool) {
	if f.Geometry.X == nil || f.Geometry.Y == nil {
		return Point{}, false
	}
	return Point{*f.Geometry.X, *f.Geometry.Y}, true
}

func (c *converter) airport(f feature) {
	a := f.Attributes
	at, ok := position(f)
	if !ok || a.text("TYPE_CODE") == "HP" || a.text("OPERSTATUS") == "CLOSED" {
		return
	}
	record := airportRecord{key: a.text("GLOBAL_ID"), Airport: Airport{
		ID: a.text("ICAO_ID"), Name: a.text("NAME"), Lon: at[0], Lat: at[1],
	}}
	if record.ID == "" {
		record.ID = a.text("IDENT")
	}
	if elev, ok := a.number("ELEVATION"); ok && elev > -9000 && elev < 99999 {
		elev = math.Round(elev)
		record.Elev = &elev
	}
	approach, _ := a.number("IAPEXISTS")
	record.approach = approach == 1
	c.airports = append(c.airports, record)
}

func (c *converter) runway(f feature) {
	a := f.Attributes
	name, id := a.text("DESIGNATOR"), a.text("AIRPORT_ID")
	// H marks helipads.
	if id == "" || len(f.Geometry.Rings) == 0 || strings.HasPrefix(name, "H") {
		return
	}
	ends, ok := centerLine(f.Geometry.Rings[0])
	if !ok {
		return
	}
	// The first number of the name is the direction, in tens of degrees, of
	// flight from the end it names.
	digits := name[:len(name)-len(strings.TrimLeft(name, "0123456789"))]
	if n, err := strconv.Atoi(digits); err == nil {
		if math.Abs(math.Remainder(heading(ends[0], ends[1])-float64(10*n), 360)) > 90 {
			ends[0], ends[1] = ends[1], ends[0]
		}
	}
	length, _ := a.number("LENGTH")
	c.runways[id] = append(c.runways[id], runwayRecord{name: name, length: length, ends: ends})
}

func (c *converter) fix(f feature) {
	at, ok := position(f)
	id := f.Attributes.text("IDENT")
	if !ok || id == "" {
		return
	}
	fix := storedFix{Fix: Fix{ID: id, Lon: at[0], Lat: at[1]}}
	// Degrees, west negative. Zero placeholders cannot be told from true zero.
	if v, ok := f.Attributes.number("MAGVAR"); ok && math.Abs(v) <= 180 {
		fix.MagVar = &v
	}
	c.d.Fixes = append(c.d.Fixes, fix)
}

// navaidTypes maps the service's codes. 5, a DME alone, is left out.
var navaidTypes = map[string]string{"3": "NDB", "4": "NDB", "6": "VOR", "7": "VOR", "8": "VORTAC", "9": "TACAN"}

func (c *converter) navaid(f feature) {
	at, ok := position(f)
	kind := navaidTypes[f.Attributes.text("TYPE_CODE")]
	status := f.Attributes.text("STATUS")
	if !ok || kind == "" || status == "CLOSED" || status == "DECOMM" {
		return
	}
	c.d.Navaids = append(c.d.Navaids, Navaid{ID: f.Attributes.text("IDENT"), Type: kind, Lon: at[0], Lat: at[1]})
}

func (c *converter) airway(f feature) {
	id, level := f.Attributes.text("IDENT"), f.Attributes.text("LEVEL_")
	for _, path := range f.Geometry.Paths {
		if len(path) < 2 || id == "" {
			continue
		}
		// B means both levels; it counts as low.
		c.segments = append(c.segments, segment{id: id, low: level != "U", line: path})
	}
}

// joinSegments chains the segments of an airway that continue one another.
func joinSegments(segments []segment) []Airway {
	type end struct {
		id  string
		low bool
		at  Point
	}
	starts := make(map[end][]int)
	ends := make(map[end]int)
	for i, s := range segments {
		k := end{s.id, s.low, s.line[0]}
		starts[k] = append(starts[k], i)
		ends[end{s.id, s.low, s.line[len(s.line)-1]}]++
	}
	used := make([]bool, len(segments))
	var out []Airway
	follow := func(i int) {
		s := segments[i]
		used[i] = true
		line := slices.Clone(s.line)
		for {
			next := -1
			for _, j := range starts[end{s.id, s.low, line[len(line)-1]}] {
				if !used[j] {
					next = j
					break
				}
			}
			if next < 0 {
				break
			}
			used[next] = true
			line = append(line, segments[next].line[1:]...)
		}
		out = append(out, Airway{ID: s.id, Low: s.low, Line: simplify(line)})
	}
	// Chains from their beginnings first, then what is left, such as loops.
	for i, s := range segments {
		if !used[i] && ends[end{s.id, s.low, s.line[0]}] == 0 {
			follow(i)
		}
	}
	for i := range segments {
		if !used[i] {
			follow(i)
		}
	}
	return out
}

const (
	airportRunwayFeet = 3000
	majorRunwayFeet   = 7000
)

func (c *converter) result() (data, error) {
	d := c.d
	d.Version = fileVersion
	for _, record := range c.airports {
		a, longest := record.Airport, 0.0
		a.Runways = []Runway{}
		for _, r := range c.runways[record.key] {
			longest = max(longest, r.length)
			a.Runways = append(a.Runways, Runway{Name: r.name, Ends: r.ends})
		}
		if !record.approach && longest < airportRunwayFeet {
			continue
		}
		at := Point{a.Lon, a.Lat}
		a.Major = longest >= majorRunwayFeet || slices.ContainsFunc(d.Areas, func(area Area) bool {
			surface := area.Floor != nil && *area.Floor == 0 && area.FloorRef == "SFC"
			return (area.Kind == "B" || area.Kind == "C") && surface && contains(area.Rings, at)
		})
		d.Airports = append(d.Airports, a)
	}
	d.Airways = joinSegments(c.segments)
	// A layer that answers but yields nothing means its fields have changed.
	if len(d.Areas) == 0 || len(d.Airports) == 0 || len(d.Fixes) == 0 || len(d.Navaids) == 0 || len(d.Airways) == 0 {
		return data{}, errors.New("the downloaded data is missing a whole category; its format may have changed")
	}
	return d, nil
}
