package airspace

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"math"
	"os"
	"runtime/debug"
	"sync"
	"time"
)

// Radius is how far around the receiver the map reaches, in nautical miles.
const Radius = 150

// Response is the gzip compressed JSON of the map around the receiver. The zero
// value means there is no map.
type Response struct {
	Gzip []byte
	ETag string
	// Primary is the id of the primary airport, empty without one.
	Primary string
}

type area struct {
	Available bool      `json:"available"`
	Source    string    `json:"source"`
	FetchedAt int64     `json:"fetched_at"`
	MagVar    *float64  `json:"mag_var,omitempty"`
	Areas     []Area    `json:"areas"`
	Airports  []Airport `json:"airports"`
	Fixes     []Fix     `json:"fixes"`
	Navaids   []Navaid  `json:"navaids"`
	Airways   []Airway  `json:"airways"`
}

// Service cuts the map around one place out of the map file. Only that cut is
// held in memory.
type Service struct {
	path     string
	lat, lon float64
	log      *slog.Logger

	mu       sync.Mutex
	modified time.Time
	size     int64
	response Response
}

// NewService returns a Service for the receiver at lat, lon.
func NewService(dataDir string, lat, lon float64, log *slog.Logger) *Service {
	if log == nil {
		log = slog.Default()
	}
	return &Service{path: Path(dataDir), lat: lat, lon: lon, log: log}
}

// Response returns the current map, reading the file again when it changed. A
// file that cannot be read leaves the previous map in place.
func (s *Service) Response() Response {
	s.mu.Lock()
	defer s.mu.Unlock()
	info, err := os.Stat(s.path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		s.response, s.modified, s.size = Response{}, time.Time{}, 0
	case err != nil:
		s.log.Error("map data", "error", err)
	case !info.ModTime().Equal(s.modified) || info.Size() != s.size:
		// Noted even on failure, so that a damaged file is reported once.
		s.modified, s.size = info.ModTime(), info.Size()
		response, err := s.load()
		if err != nil {
			s.log.Error("map data not loaded", "error", err)
		} else {
			s.response = response
		}
		// The whole country was in memory for a moment; give it back.
		debug.FreeOSMemory()
	}
	return s.response
}

func read(path string) (d data, err error) {
	f, err := os.Open(path)
	if err != nil {
		return d, err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	z, err := gzip.NewReader(f)
	if err != nil {
		return d, fmt.Errorf("read %s: %w", path, err)
	}
	dec := json.NewDecoder(z)
	if err := dec.Decode(&d); err != nil {
		return d, fmt.Errorf("read %s: %w", path, err)
	}
	// Reading to the end verifies the checksum.
	if _, err := io.Copy(io.Discard, z); err != nil {
		return d, fmt.Errorf("read %s: %w", path, err)
	}
	if d.Version != fileVersion {
		return d, fmt.Errorf("read %s: unsupported version %d; run -fetch-maps", path, d.Version)
	}
	return d, nil
}

func (s *Service) load() (Response, error) {
	d, err := read(s.path)
	if err != nil {
		return Response{}, err
	}
	var body bytes.Buffer
	z := gzip.NewWriter(&body)
	around := cut(d, s.lat, s.lon)
	id := ""
	if i := primary(around.Airports, d.Areas, s.lat, s.lon); i >= 0 {
		around.Airports[i].Primary = true
		id = around.Airports[i].ID
	}
	if err := errors.Join(json.NewEncoder(z).Encode(around), z.Close()); err != nil {
		return Response{}, fmt.Errorf("encode map: %w", err)
	}
	sum := sha256.Sum256(body.Bytes())
	return Response{Gzip: bytes.Clone(body.Bytes()), ETag: fmt.Sprintf(`W/"%x"`, sum[:16]), Primary: id}, nil
}

// round keeps about ten metres, which is finer than the simplification.
func round(v float64) float64 { return math.Round(v*1e4) / 1e4 }

func roundLine(line Line) Line {
	out := make(Line, len(line))
	for i, p := range line {
		out[i] = Point{round(p[0]), round(p[1])}
	}
	return out
}

// cut keeps everything that touches the circle of Radius around lat, lon.
func cut(d data, lat, lon float64) area {
	p := newPlane(lon, lat)
	within := func(lon, lat float64) bool {
		x, y := p.xy(Point{lon, lat})
		return math.Hypot(x, y) <= Radius
	}
	out := area{
		Available: true, Source: Source, FetchedAt: d.FetchedAt,
		Areas: []Area{}, Airports: []Airport{}, Fixes: []Fix{}, Navaids: []Navaid{}, Airways: []Airway{},
	}
	for _, a := range d.Areas {
		touches := contains(a.Rings, Point{lon, lat})
		for i := 0; !touches && i < len(a.Rings); i++ {
			touches = p.lineWithin(a.Rings[i], Radius)
		}
		if !touches {
			continue
		}
		rings := make([]Line, len(a.Rings))
		for i, ring := range a.Rings {
			rings[i] = roundLine(ring)
		}
		a.Rings = rings
		out.Areas = append(out.Areas, a)
	}
	for _, a := range d.Airports {
		if !within(a.Lon, a.Lat) {
			continue
		}
		a.Lat, a.Lon = round(a.Lat), round(a.Lon)
		runways := make([]Runway, len(a.Runways))
		for i, r := range a.Runways {
			ends := roundLine(r.Ends[:])
			runways[i] = Runway{Name: r.Name, Ends: [2]Point{ends[0], ends[1]}}
		}
		a.Runways = runways
		out.Airports = append(out.Airports, a)
	}
	nearest := math.Inf(1)
	for _, f := range d.Fixes {
		x, y := p.xy(Point{f.Lon, f.Lat})
		distance := math.Hypot(x, y)
		if f.MagVar != nil && distance < nearest {
			nearest = distance
			v := math.Round(*f.MagVar*10) / 10
			out.MagVar = &v
		}
		if distance <= Radius {
			out.Fixes = append(out.Fixes, Fix{ID: f.ID, Lat: round(f.Lat), Lon: round(f.Lon)})
		}
	}
	for _, n := range d.Navaids {
		if within(n.Lon, n.Lat) {
			n.Lat, n.Lon = round(n.Lat), round(n.Lon)
			out.Navaids = append(out.Navaids, n)
		}
	}
	for _, a := range d.Airways {
		if p.lineWithin(a.Line, Radius) {
			a.Line = roundLine(a.Line)
			out.Airways = append(out.Airways, a)
		}
	}
	return out
}
