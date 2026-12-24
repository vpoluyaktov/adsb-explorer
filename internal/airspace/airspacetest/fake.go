// Package airspacetest is a local stand-in for the FAA's map service, with
// synthetic data around latitude 10, longitude 20.
package airspacetest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
)

type record = map[string]any

// Fake answers like the map service.
type Fake struct {
	// FailNext requests are answered with an error inside a 200 answer.
	FailNext int
	// ExtraCount is added to every record count.
	ExtraCount int
	// PageLimit caps the records of one answer, if positive.
	PageLimit int

	mu       sync.Mutex
	requests []string
	layers   map[string][]record
}

func box(lon, lat, halfWidth, halfHeight float64) [][][2]float64 {
	w, e, s, n := lon-halfWidth, lon+halfWidth, lat-halfHeight, lat+halfHeight
	return [][][2]float64{{{w, s}, {e, s}, {e, n}, {w, n}, {w, s}}}
}

func at(lon, lat float64) record { return record{"x": lon, "y": lat} }

func area(attributes record, lon, lat, half float64) record {
	return record{"attributes": attributes, "geometry": record{"rings": box(lon, lat, half, half)}}
}

func point(attributes record, lon, lat float64) record {
	return record{"attributes": attributes, "geometry": at(lon, lat)}
}

func limits(a record, lower any, lowerCode string, upper any, uom, upperCode string) record {
	a["LOWER_VAL"], a["LOWER_UOM"], a["LOWER_CODE"] = lower, "FT", lowerCode
	a["UPPER_VAL"], a["UPPER_UOM"], a["UPPER_CODE"] = upper, uom, upperCode
	return a
}

func path(ident string, points ...[2]float64) record {
	return record{"attributes": record{"IDENT": ident, "LEVEL_": "L"}, "geometry": record{"paths": []any{points}}}
}

// New returns a Fake with a little of every layer, partly near the receiver and
// partly far from it.
func New() *Fake {
	return &Fake{layers: map[string][]record{
		"Class_Airspace": {
			area(limits(record{"NAME": "EXAMPLE CLASS B", "CLASS": "B"}, 0, "SFC", 12500, "FT", "MSL"), 20.1, 10.1, 0.15),
			area(limits(record{"NAME": "FAR CLASS D", "CLASS": "D"}, 0, "SFC", 2500, "FT", "MSL"), 40, 30, 0.1),
			// Its edge is far off, but the receiver is inside.
			area(limits(record{"NAME": "WIDE MODE C", "CLASS": "Other", "TYPE_CODE": "MODE-C"}, 0, "SFC", -9998, "", ""), 20, 10, 5),
		},
		"Special_Use_Airspace": {
			area(limits(record{"NAME": "R-0001", "TYPE_CODE": "R"}, "500", "SFC", "180", "FL", "STD"), 19, 11, 0.2),
		},
		"Boundary_Airspace": {
			area(limits(record{"NAME": "EXAMPLE", "TYPE_CODE": "ARTCC"}, -9998, "", -9998, "", ""), 22, 10, 1),
		},
		"US_Airport": {
			point(record{"GLOBAL_ID": "A1", "IDENT": "XXX", "ICAO_ID": "KXXX", "NAME": "Example", "ELEVATION": 433.2,
				"TYPE_CODE": "AD", "IAPEXISTS": 0}, 20.1, 10.1),
			point(record{"GLOBAL_ID": "A2", "IDENT": "0XX1", "NAME": "Short Strip", "TYPE_CODE": "AD"}, 20.2, 10.2),
			point(record{"GLOBAL_ID": "A3", "IDENT": "0XX2", "NAME": "Heliport", "TYPE_CODE": "HP", "IAPEXISTS": 1}, 20, 10),
		},
		"Runways": {
			{"attributes": record{"AIRPORT_ID": "A1", "DESIGNATOR": "09/27", "LENGTH": 14000},
				"geometry": record{"rings": box(20.1, 10.11, 0.02, 0.0003)}},
			{"attributes": record{"AIRPORT_ID": "A2", "DESIGNATOR": "18/36", "LENGTH": 900},
				"geometry": record{"rings": box(20.2, 10.2, 0.0002, 0.001)}},
		},
		"DesignatedPoints": {
			point(record{"IDENT": "FIXAA", "MAGVAR": -5.24}, 20.5, 10.5),
			point(record{"IDENT": "FARAA", "MAGVAR": 12}, 40, 30),
		},
		"NAVAIDSystem": {
			point(record{"IDENT": "XXX", "TYPE_CODE": 8, "STATUS": "IFR"}, 20.2, 10.4),
			point(record{"IDENT": "DME", "TYPE_CODE": 5, "STATUS": "IFR"}, 20.2, 10.4),
		},
		"ATS_Route": {
			// Two segments that join, listed out of order.
			path("V23", [2]float64{20.4, 10.6}, [2]float64{21, 10.6}),
			path("V23", [2]float64{20.1, 10.1}, [2]float64{20.4, 10.6}),
		},
	}}
}

// Requests returns the query strings received so far, each after its layer.
func (f *Fake) Requests() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.requests)
}

// ServeHTTP implements http.Handler.
func (f *Fake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	layer, _, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
	f.requests = append(f.requests, layer+"?"+r.URL.RawQuery)
	reply, err := f.reply(layer, r)
	if err != nil {
		reply = record{"error": record{"code": 400, "message": err.Error()}}
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(reply); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func (f *Fake) reply(layer string, r *http.Request) (record, error) {
	if f.FailNext > 0 {
		f.FailNext--
		return nil, fmt.Errorf("try again")
	}
	records, ok := f.layers[layer]
	if !ok {
		return nil, fmt.Errorf("no layer %q", layer)
	}
	if r.URL.Query().Get("returnCountOnly") == "true" {
		return record{"count": len(records) + f.ExtraCount}, nil
	}
	offset, err := strconv.Atoi(r.URL.Query().Get("resultOffset"))
	if err != nil {
		return nil, err
	}
	features := []record{}
	for i := offset; i < len(records); i++ {
		if f.PageLimit > 0 && len(features) == f.PageLimit {
			break
		}
		attributes := record{"OBJECTID": i + 1}
		for k, v := range records[i]["attributes"].(record) {
			attributes[k] = v
		}
		features = append(features, record{"attributes": attributes, "geometry": records[i]["geometry"]})
	}
	return record{"features": features}, nil
}
