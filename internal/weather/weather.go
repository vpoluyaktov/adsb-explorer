// Package weather reads the altimeter setting of one airport from the Aviation
// Weather Center's file of all current reports.
//
// Privacy: the request is always for the whole file, so it names no station and
// no area. The station is picked here.
package weather

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// FileURL is the file with all current reports.
	FileURL = "https://aviationweather.gov/data/cache/metars.cache.csv.gz"
	// Source is the attribution of the data.
	Source = "Aviation Weather Center"

	userAgent   = "flight-map/1.0"
	timeout     = 20 * time.Second
	interval    = 10 * time.Minute // between attempts
	maxAge      = 2 * time.Hour    // of a report that is shown
	maxAhead    = 10 * time.Minute // a later time is a mistake
	maxPacked   = 4 << 20
	maxUnpacked = 32 << 20
	lowest      = 25.0 // inHg
	highest     = 32.0
)

// Report is what a page receives. All but Available is absent without a report.
type Report struct {
	Available  bool    `json:"available"`
	Station    string  `json:"station,omitempty"`
	Altimeter  float64 `json:"altimeter,omitempty"` // inHg
	ObservedAt int64   `json:"observed_at,omitempty"`
	Source     string  `json:"source,omitempty"`
}

type observation struct {
	altimeter float64
	at        time.Time
}

// Options configures a Service. Station is required.
type Options struct {
	// Station names the airport whose pressure is wanted, empty for none.
	Station func() string
	URL     string // FileURL if empty
	Client  *http.Client
	Clock   func() time.Time
	Logger  *slog.Logger
}

// Service holds the pressure of each station in the last files.
type Service struct {
	opts Options

	ctx     context.Context
	cancel  context.CancelFunc
	fetches sync.WaitGroup

	mu       sync.Mutex
	closed   bool
	running  bool
	asked    time.Time // start of the last attempt
	failing  bool
	etag     string
	stations map[string]observation
}

// New returns a Service. Close it to end a running download.
func New(opts Options) *Service {
	if opts.URL == "" {
		opts.URL = FileURL
	}
	if opts.Client == nil {
		opts.Client = &http.Client{Timeout: timeout}
	}
	if opts.Clock == nil {
		opts.Clock = time.Now
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	s := &Service{opts: opts, stations: map[string]observation{}}
	s.ctx, s.cancel = context.WithCancel(context.Background())
	return s
}

// Get answers with what is known now and starts a download when one is due. It
// never waits for it.
func (s *Service) Get() Report {
	station := s.opts.Station()
	if station == "" {
		return Report{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.opts.Clock()
	if !s.closed && !s.running && (s.asked.IsZero() || now.Sub(s.asked) >= interval) {
		s.running, s.asked = true, now
		s.fetches.Go(s.fetch)
	}
	seen, ok := s.stations[station]
	if !ok || now.Sub(seen.at) > maxAge {
		return Report{}
	}
	return Report{Available: true, Station: station, Altimeter: seen.altimeter, ObservedAt: seen.at.Unix(), Source: Source}
}

// Close ends a running download.
func (s *Service) Close() {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	s.cancel()
	s.fetches.Wait()
}

func (s *Service) fetch() {
	s.mu.Lock()
	etag := s.etag
	s.mu.Unlock()
	found, etag, err := s.download(etag)

	s.mu.Lock()
	defer s.mu.Unlock()
	s.running = false
	switch {
	case s.ctx.Err() != nil:
		return // shutting down
	case err != nil:
		if !s.failing {
			s.opts.Logger.Warn("weather not loaded", "error", err)
		}
		s.failing = true
		return
	case s.failing:
		s.opts.Logger.Info("weather loaded again")
		s.failing = false
	}
	s.etag = etag
	oldest := s.opts.Clock().Add(-maxAge)
	for station, o := range found {
		if before, ok := s.stations[station]; !ok || !o.at.Before(before.at) {
			s.stations[station] = o
		}
	}
	for station, o := range s.stations {
		if o.at.Before(oldest) {
			delete(s.stations, station)
		}
	}
}

// download returns nothing new, and the same tag, when the file is unchanged.
func (s *Service) download(etag string) (found map[string]observation, tag string, err error) {
	ctx, cancel := context.WithTimeout(s.ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.opts.URL, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("User-Agent", userAgent)
	// The file is compressed already and is unpacked here.
	req.Header.Set("Accept-Encoding", "identity")
	if etag != "" {
		req.Header.Set("If-None-Match", etag)
	}
	res, err := s.opts.Client.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer func() { err = errors.Join(err, res.Body.Close()) }()
	switch res.StatusCode {
	case http.StatusNotModified:
		return nil, etag, nil
	case http.StatusOK:
	default:
		return nil, "", fmt.Errorf("the server answered %d", res.StatusCode)
	}
	packed, err := readAtMost(res.Body, maxPacked)
	if err != nil {
		return nil, "", err
	}
	z, err := gzip.NewReader(bytes.NewReader(packed))
	if err != nil {
		return nil, "", fmt.Errorf("unpack: %w", err)
	}
	// Read to the end, which also verifies the checksum.
	text, err := readAtMost(z, maxUnpacked)
	if err != nil {
		return nil, "", err
	}
	found, err = parse(text, s.opts.Clock())
	return found, res.Header.Get("ETag"), err
}

func readAtMost(r io.Reader, limit int) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, int64(limit)+1))
	if err != nil {
		return nil, fmt.Errorf("read: %w", err)
	}
	if len(data) > limit {
		return nil, fmt.Errorf("the file is larger than %d bytes", limit)
	}
	return data, nil
}

// parse reads the newest pressure of every station. Columns are found by their
// names; lines before the header are skipped, as are unusable rows.
func parse(text []byte, now time.Time) (map[string]observation, error) {
	r := csv.NewReader(bytes.NewReader(text))
	r.FieldsPerRecord = -1
	r.ReuseRecord = true
	r.LazyQuotes = true
	station, observed, altimeter := -1, -1, -1
	out := map[string]observation{}
	for {
		row, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("read the file: %w", err)
		}
		if station < 0 {
			i, j, k := slices.Index(row, "station_id"), slices.Index(row, "observation_time"), slices.Index(row, "altim_in_hg")
			if i >= 0 && j >= 0 && k >= 0 {
				station, observed, altimeter = i, j, k
			}
			continue
		}
		if len(row) <= max(station, observed, altimeter) {
			continue
		}
		inches, err := strconv.ParseFloat(row[altimeter], 64)
		// Written this way round so that NaN is refused.
		if err != nil || !(inches >= lowest && inches <= highest) {
			continue
		}
		at, err := time.Parse(time.RFC3339, row[observed])
		if err != nil || at.After(now.Add(maxAhead)) {
			continue
		}
		id := strings.Clone(row[station])
		if before, ok := out[id]; id != "" && (!ok || at.After(before.at)) {
			out[id] = observation{altimeter: math.Round(inches*100) / 100, at: at}
		}
	}
	if station < 0 {
		return nil, errors.New("the file has no header with the expected columns")
	}
	return out, nil
}
