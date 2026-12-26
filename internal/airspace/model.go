// Package airspace downloads the FAA's map data for the whole country and
// serves the part around the receiver.
//
// Privacy: nothing here sends the receiver's position anywhere. The download is
// always of the whole country, and the area is cut out locally.
package airspace

import "path/filepath"

// Source is the attribution of the data.
const Source = "Federal Aviation Administration, Aeronautical Information Services"

const (
	dirName  = "airspace"
	fileName = "faa.json.gz"
	// fileVersion changes when stored data can no longer be read as before.
	fileVersion = 1
)

// Path is the map file in the data folder.
func Path(dataDir string) string { return filepath.Join(dataDir, dirName, fileName) }

// Point is [longitude, latitude].
type Point [2]float64

// Line is a polyline or a closed ring.
type Line []Point

// Area is one piece of airspace. Nil and empty values are unknown.
type Area struct {
	Kind       string   `json:"kind"`
	Name       string   `json:"name"`
	Floor      *float64 `json:"floor,omitempty"`
	FloorRef   string   `json:"floor_ref,omitempty"`
	Ceiling    *float64 `json:"ceiling,omitempty"`
	CeilingRef string   `json:"ceiling_ref,omitempty"`
	Rings      []Line   `json:"rings"`
}

// Runway is a center line; the first end is the one named first.
type Runway struct {
	Name string   `json:"name"`
	Ends [2]Point `json:"ends"`
}

// Airport is an airport with its runways.
type Airport struct {
	ID    string   `json:"id"`
	Name  string   `json:"name"`
	Lat   float64  `json:"lat"`
	Lon   float64  `json:"lon"`
	Elev  *float64 `json:"elev,omitempty"`
	Major bool     `json:"major"`
	// Primary marks at most one airport of a response; it is not stored.
	Primary bool `json:"primary,omitempty"`
	// Runways is never nil.
	Runways []Runway `json:"runways"`
}

// Fix is a named point.
type Fix struct {
	ID  string  `json:"id"`
	Lat float64 `json:"lat"`
	Lon float64 `json:"lon"`
}

// storedFix also keeps the magnetic variation, east positive.
type storedFix struct {
	Fix
	MagVar *float64 `json:"mag_var,omitempty"`
}

// Navaid is a radio navigation aid.
type Navaid struct {
	ID   string  `json:"id"`
	Type string  `json:"type"`
	Lat  float64 `json:"lat"`
	Lon  float64 `json:"lon"`
}

// Airway is a stretch of an airway.
type Airway struct {
	ID   string `json:"id"`
	Low  bool   `json:"low"`
	Line Line   `json:"line"`
}

// data is the content of the map file, the whole country.
type data struct {
	Version   int         `json:"version"`
	FetchedAt int64       `json:"fetched_at"`
	Areas     []Area      `json:"areas"`
	Airports  []Airport   `json:"airports"`
	Fixes     []storedFix `json:"fixes"`
	Navaids   []Navaid    `json:"navaids"`
	Airways   []Airway    `json:"airways"`
}
