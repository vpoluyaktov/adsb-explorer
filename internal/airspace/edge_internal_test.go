package airspace

import (
	"math"
	"testing"
)

// The receiver is at lat 10, lon 20; east and north are offsets in nm.
func offset(east, north float64) Point {
	return newPlane(20, 10).point(east, north)
}

func ring(corners ...[2]float64) Line {
	var out Line
	for _, c := range corners {
		out = append(out, offset(c[0], c[1]))
	}
	return append(out, out[0])
}

func square(east, north, half float64) Line {
	return ring([2]float64{east - half, north - half}, [2]float64{east + half, north - half},
		[2]float64{east + half, north + half}, [2]float64{east - half, north + half})
}

func TestCutKeepsWhatTouchesTheCircle(t *testing.T) {
	for name, tt := range map[string]struct {
		rings []Line
		want  bool
	}{
		"inside":                     {[]Line{square(0, 50, 5)}, true},
		"outside":                    {[]Line{square(0, 200, 5)}, false},
		"bounding box only":          {[]Line{square(120, 120, 5)}, false},
		"edge crosses, no corner in": {[]Line{ring([2]float64{-400, 100}, [2]float64{400, 100}, [2]float64{0, 600})}, true},
		"surrounds the whole circle": {[]Line{square(0, 0, 400)}, true},
		"circle in a hole":           {[]Line{square(0, 0, 400), square(0, 0, 300)}, false},
		"receiver in a small hole":   {[]Line{square(0, 0, 400), square(0, 0, 10)}, true},
		"second ring touches":        {[]Line{square(0, 500, 5), square(10, 10, 5)}, true},
		"just inside the radius":     {[]Line{square(0, 154.9, 5)}, true},
		"just outside the radius":    {[]Line{square(0, 155.1, 5)}, false},
	} {
		got := cut(data{Areas: []Area{{Kind: "R", Rings: tt.rings}}}, 10, 20)
		if (len(got.Areas) == 1) != tt.want {
			t.Errorf("%s: kept %t, want %t", name, len(got.Areas) == 1, tt.want)
		}
		// Holes survive the cut.
		if tt.want && len(got.Areas) == 1 && len(got.Areas[0].Rings) != len(tt.rings) {
			t.Errorf("%s: %d rings", name, len(got.Areas[0].Rings))
		}
	}
}

func TestCutAirwaysAndMagneticVariation(t *testing.T) {
	far := offset(0, 300)
	v := 7.25
	got := cut(data{
		Airways: []Airway{
			{ID: "cross", Line: Line{offset(-400, 100), offset(400, 100)}},
			{ID: "far", Line: Line{offset(-400, 200), offset(400, 200)}},
		},
		Fixes: []storedFix{{Fix: Fix{ID: "NONE", Lon: 20, Lat: 10}}, {Fix: Fix{ID: "FAR", Lon: far[0], Lat: far[1]}, MagVar: &v}},
	}, 10, 20)
	if len(got.Airways) != 1 || got.Airways[0].ID != "cross" {
		t.Errorf("airways %+v", got.Airways)
	}
	if len(got.Fixes) != 1 || got.MagVar == nil || math.Abs(*got.MagVar-7.3) > 0.05 {
		t.Errorf("fixes %+v, mag_var %v", got.Fixes, got.MagVar)
	}
}

func TestPlaceholderAltitudes(t *testing.T) {
	for _, tt := range []struct {
		value     any
		uom, code string
		want      float64
		ref       string
	}{
		{999999.0, "FT", "MSL", -1, ""}, {"999999", "FT", "MSL", -1, ""}, {-9998.0, "FT", "MSL", -1, ""},
		{"-9998", "", "", -1, ""}, {99999.0, "FT", "MSL", -1, ""}, {9999.0, "FT", "", -1, ""}, {nil, "", "", -1, ""},
		{"", "FT", "MSL", -1, ""}, {"NaN", "FT", "MSL", -1, ""}, {-9998.0, "FL", "STD", -1, ""},
		{0.0, "FT", "SFC", 0, "SFC"}, {9999.0, "FT", "MSL", 9999, "MSL"}, {180.0, "FL", "STD", 18000, "STD"},
		{-9998.0, "", "UNLTD", -1, "UNL"},
	} {
		feet, ref := attributes{"UPPER_VAL": tt.value, "UPPER_UOM": tt.uom, "UPPER_CODE": tt.code}.altitude("UPPER")
		if ref != tt.ref || (tt.want < 0) != (feet == nil) || (feet != nil && *feet != tt.want) {
			t.Errorf("%v %s %s: %v %q", tt.value, tt.uom, tt.code, feet, ref)
		}
	}
}
