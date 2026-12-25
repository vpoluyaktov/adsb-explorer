package airspace

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

// BaseURL is the FAA's public ArcGIS service.
const BaseURL = "https://services6.arcgis.com/ssFJjBXIUyZDrSYZ/arcgis/rest/services"

const (
	userAgent      = "flight-map/1.0"
	requestTimeout = 2 * time.Minute
	attempts       = 4
	maxResponse    = 256 << 20
)

// Fetcher downloads the map data. All fields are optional.
type Fetcher struct {
	// BaseURL replaces the FAA service, for tests.
	BaseURL string
	Client  *http.Client
	Logger  *slog.Logger
	// Backoff is the wait after a first failure, doubled after each further
	// one; 2s by default.
	Backoff time.Duration
}

type feature struct {
	Attributes attributes `json:"attributes"`
	Geometry   struct {
		X     *float64 `json:"x"`
		Y     *float64 `json:"y"`
		Rings []Line   `json:"rings"`
		Paths []Line   `json:"paths"`
	} `json:"geometry"`
}

type answer struct {
	Error *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
	Count    *int      `json:"count"`
	Features []feature `json:"features"`
}

// Fetch downloads every layer and replaces the map file in dataDir. Any failure
// leaves the old file.
func (f Fetcher) Fetch(ctx context.Context, dataDir string) error {
	if f.BaseURL == "" {
		f.BaseURL = BaseURL
	}
	if f.Client == nil {
		f.Client = &http.Client{}
	}
	if f.Logger == nil {
		f.Logger = slog.Default()
	}
	if f.Backoff <= 0 {
		f.Backoff = 2 * time.Second
	}

	c := newConverter()
	for _, l := range c.layers() {
		n, err := f.layer(ctx, l)
		if err != nil {
			return fmt.Errorf("download %s: %w", l.name, err)
		}
		f.Logger.Info("downloaded map layer", "layer", l.name, "records", n)
	}
	d, err := c.result()
	if err != nil {
		return err
	}
	d.FetchedAt = time.Now().Unix()
	return write(Path(dataDir), d)
}

// layer passes every record of a layer to l.add and returns how many there were.
func (f Fetcher) layer(ctx context.Context, l layer) (int, error) {
	count, err := f.query(ctx, l.name, url.Values{"where": {l.where}, "returnCountOnly": {"true"}})
	if err != nil {
		return 0, err
	}
	if count.Count == nil || *count.Count <= 0 {
		return 0, errors.New("no record count, or no records")
	}
	seen := make(map[int64]bool, *count.Count)
	for offset := 0; offset < *count.Count; {
		params := url.Values{
			"where":             {l.where},
			"outFields":         {"OBJECTID," + l.fields},
			"orderByFields":     {"OBJECTID"},
			"resultOffset":      {strconv.Itoa(offset)},
			"resultRecordCount": {strconv.Itoa(l.page)},
			"outSR":             {"4326"},
			"geometryPrecision": {"5"},
		}
		if l.generalize {
			// About a third of the tolerance used here, to spare the transfer.
			params.Set("maxAllowableOffset", "0.0001")
		}
		page, err := f.query(ctx, l.name, params)
		if err != nil {
			return 0, err
		}
		if len(page.Features) == 0 {
			break
		}
		offset += len(page.Features)
		for _, record := range page.Features {
			id, ok := record.Attributes.number("OBJECTID")
			if !ok || seen[int64(id)] {
				return 0, errors.New("records without or with repeated OBJECTID")
			}
			seen[int64(id)] = true
			l.add(record)
		}
	}
	if len(seen) != *count.Count {
		return 0, fmt.Errorf("got %d records, expected %d", len(seen), *count.Count)
	}
	return len(seen), nil
}

// query asks one question, retrying with backoff.
func (f Fetcher) query(ctx context.Context, name string, params url.Values) (answer, error) {
	params.Set("f", "json")
	address := f.BaseURL + "/" + name + "/FeatureServer/0/query"
	wait := f.Backoff
	for attempt := 1; ; attempt++ {
		a, err := f.once(ctx, address, params)
		if err == nil || attempt == attempts || ctx.Err() != nil {
			return a, err
		}
		f.Logger.Warn("map request failed, retrying", "layer", name, "error", err, "in", wait)
		select {
		case <-ctx.Done():
			return answer{}, ctx.Err()
		case <-time.After(wait):
		}
		wait *= 2
	}
}

func (f Fetcher) once(ctx context.Context, address string, params url.Values) (a answer, err error) {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address+"?"+params.Encode(), nil)
	if err != nil {
		return a, err
	}
	req.Header.Set("User-Agent", userAgent)
	res, err := f.Client.Do(req)
	if err != nil {
		return a, err
	}
	defer func() { err = errors.Join(err, res.Body.Close()) }()
	if res.StatusCode != http.StatusOK {
		return a, fmt.Errorf("status %d", res.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, maxResponse)).Decode(&a); err != nil {
		return a, fmt.Errorf("decode: %w", err)
	}
	// The service reports failures inside answers with status 200.
	if a.Error != nil {
		return a, fmt.Errorf("service error %d: %s", a.Error.Code, a.Error.Message)
	}
	return a, nil
}

// write replaces path atomically.
func write(path string, d data) (err error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create map folder: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".faa-*")
	if err != nil {
		return fmt.Errorf("create map file: %w", err)
	}
	defer func() {
		if err != nil {
			if rerr := os.Remove(tmp.Name()); rerr != nil && !errors.Is(rerr, fs.ErrNotExist) {
				err = errors.Join(err, rerr)
			}
		}
	}()
	z := gzip.NewWriter(tmp)
	err = errors.Join(json.NewEncoder(z).Encode(d), z.Close(), tmp.Sync(), tmp.Close())
	if err != nil {
		return fmt.Errorf("write map file: %w", err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("replace map file: %w", err)
	}
	return nil
}
