package airspace

import "testing"

func TestPrimaryAirport(t *testing.T) {
	t.Parallel()
	// Around lat 10, lon 20; a runway of length degrees of latitude.
	airport := func(id string, lat, length float64, major bool) Airport {
		return Airport{ID: id, Lat: lat, Lon: 20, Major: major,
			Runways: []Runway{{Ends: [2]Point{{20, lat}, {20, lat + length}}}}}
	}
	floor := 0.0
	square := func(kind, ref string, lat float64) Area {
		return Area{Kind: kind, Floor: &floor, FloorRef: ref, Rings: []Line{{
			{19.95, lat - 0.05}, {20.05, lat - 0.05}, {20.05, lat + 0.05}, {19.95, lat + 0.05}, {19.95, lat - 0.05}}}}
	}
	long, short := airport("KLNG", 10.2, 0.04, true), airport("KSHO", 10.4, 0.02, true)
	two := airport("KTWO", 10.6, 0.015, true)
	two.Runways = append(two.Runways, two.Runways[0], two.Runways[0])
	for _, tt := range []struct {
		name     string
		airports []Airport
		areas    []Area
		want     string
	}{
		{"none", nil, nil, ""},
		{"not major", []Airport{airport("KSML", 10, 0.05, false)}, nil, ""},
		{"beyond 60 nm", []Airport{airport("KFAR", 11.01, 0.05, true)}, nil, ""},
		{"just within", []Airport{airport("KFAR", 10.99, 0.05, true)}, nil, "KFAR"},
		{"longest", []Airport{short, long}, nil, "KLNG"},
		{"total of all runways", []Airport{long, two}, nil, "KTWO"},
		{"class C first", []Airport{long, short}, []Area{square("C", "SFC", 10.4)}, "KSHO"},
		{"class B before C", []Airport{short, long}, []Area{square("C", "SFC", 10.4), square("B", "SFC", 10.2)}, "KLNG"},
		{"class D and upper shelves do not count", []Airport{long, short}, []Area{square("D", "SFC", 10.4), square("B", "MSL", 10.4)}, "KLNG"},
		{"then nearer", []Airport{airport("KBBB", 10.4, 0.02, true), airport("KCCC", 9.8, 0.02, true)}, nil, "KCCC"},
		{"then id", []Airport{airport("KBBB", 10, 0.02, true), airport("KAAA", 10, 0.02, true)}, nil, "KAAA"},
	} {
		got := ""
		if i := primary(tt.airports, tt.areas, 10, 20); i >= 0 {
			got = tt.airports[i].ID
		}
		if got != tt.want {
			t.Errorf("%s: %q, want %q", tt.name, got, tt.want)
		}
	}
}
