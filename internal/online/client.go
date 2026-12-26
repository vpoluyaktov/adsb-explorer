package online

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"adsb-explorer/internal/aircraft"
)

// BaseURL is the service used by default.
const BaseURL = "https://api.adsb.lol"

const (
	requestTimeout = 10 * time.Second
	maxResponse    = 8 << 20
	userAgent      = "flight-map/1.0"
)

// Source asks for the aircraft within radius nm of a point.
type Source interface {
	Aircraft(ctx context.Context, lat, lon float64, radius int) ([]Aircraft, error)
}

// Errors of a Client. They name neither the URL nor the key, so they can be
// logged.
var (
	errUnreachable = errors.New("the service cannot be reached")
	errAnswer      = errors.New("the service sent an answer that cannot be read")
)

type statusError int

func (e statusError) Error() string { return fmt.Sprintf("the service answered %d", int(e)) }

// tooMany is a 429; after is how long to wait, 0 if not said.
type tooMany struct{ after time.Duration }

func (tooMany) Error() string { return "the service answered 429" }

// Client is the Source for adsb.lol.
type Client struct {
	base, key string
	http      *http.Client
	clock     func() time.Time
}

// NewClient returns a Client. An empty base means BaseURL; key may be empty.
func NewClient(base, key string) *Client {
	if base == "" {
		base = BaseURL
	}
	return &Client{
		base: strings.TrimSuffix(base, "/"), key: key, clock: time.Now,
		http: newHTTPClient(),
	}
}

func newHTTPClient() *http.Client {
	return &http.Client{
		Timeout: requestTimeout,
		// Keys, secrets and tokens must not follow a redirect elsewhere.
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			first := via[0].URL
			if len(via) > 3 || req.URL.Host != first.Host || req.URL.Scheme != first.Scheme {
				return errors.New("redirect refused")
			}
			return nil
		},
	}
}

// Aircraft implements Source. The ages are as of the answer.
func (c *Client) Aircraft(ctx context.Context, lat, lon float64, radius int) (list []Aircraft, err error) {
	url := fmt.Sprintf("%s/v2/point/%.1f/%.1f/%d", c.base, lat, lon, radius)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, errUnreachable
	}
	// Compression is asked for and undone by the transport.
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/json")
	if c.key != "" {
		req.Header.Set("x-api-key", c.key)
	}
	res, err := c.http.Do(req)
	if err != nil {
		// The cause would carry the URL.
		return nil, errUnreachable
	}
	defer func() {
		// Nothing is left to do about a failed close of a read body.
		_ = res.Body.Close()
	}()
	switch {
	case res.StatusCode == http.StatusTooManyRequests:
		return nil, tooMany{after: retryAfter(res.Header.Get("Retry-After"), c.clock())}
	case res.StatusCode != http.StatusOK:
		return nil, statusError(res.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, maxResponse+1))
	if err != nil || len(data) > maxResponse {
		return nil, errAnswer
	}
	return parse(data)
}

func retryAfter(value string, now time.Time) time.Duration {
	if seconds, err := strconv.Atoi(value); err == nil {
		// Bounded so that it cannot overflow or stop the feature for good.
		return time.Duration(max(min(seconds, 86400), 0)) * time.Second
	}
	if at, err := http.ParseTime(value); err == nil {
		return max(min(at.Sub(now), 24*time.Hour), 0)
	}
	return 0
}

func parse(data []byte) ([]Aircraft, error) {
	var doc struct {
		AC []json.RawMessage `json:"ac"`
	}
	if err := json.Unmarshal(data, &doc); err != nil || doc.AC == nil {
		return nil, errAnswer
	}
	out := make([]Aircraft, 0, len(doc.AC))
	for _, entry := range doc.AC {
		if a, ok := parseEntry(entry); ok {
			out = append(out, a)
		}
	}
	return out, nil
}

// within reports whether an optional value lies in a range.
func within(v *float64, lo, hi float64) bool { return v == nil || *v >= lo && *v <= hi }

// parseEntry reports ok only for an airborne aircraft with a recent position
// and possible values.
func parseEntry(entry []byte) (Aircraft, bool) {
	base, keep, err := aircraft.ParseEntry(entry)
	var extra struct {
		Registration string `json:"r"`
		Type         string `json:"t"`
	}
	if err != nil || !keep || json.Unmarshal(entry, &extra) != nil {
		return Aircraft{}, false
	}
	switch {
	case !validHex(base.Hex), base.OnGround, base.Lat == nil, base.SeenPos == nil,
		!within(base.Lat, -90, 90), !within(base.Lon, -180, 180), !within(base.SeenPos, 0, maxAgeSeconds),
		!within(base.Seen, 0, maxAgeSeconds), !within(base.Altitude, -2000, 100_000):
		return Aircraft{}, false
	}
	a := Aircraft{
		Hex: base.Hex, Flight: short(base.Flight, 8), Registration: short(extra.Registration, 12),
		Type: short(extra.Type, 8), Squawk: short(base.Squawk, 4),
		Lat: *base.Lat, Lon: *base.Lon, Altitude: base.Altitude, SeenPos: *base.SeenPos, Seen: base.Seen,
	}
	// An impossible extra value is left out; the aircraft is still there.
	if within(base.Speed, 0, 3000) {
		a.Speed = base.Speed
	}
	if within(base.Track, 0, 360) {
		a.Track = base.Track
	}
	if within(base.VertRate, -60_000, 60_000) {
		a.VertRate = base.VertRate
	}
	return a, true
}

// validHex excludes the "~" addresses, which do not identify an aircraft.
func validHex(hex string) bool {
	if len(hex) != 6 {
		return false
	}
	_, err := strconv.ParseUint(hex, 16, 32)
	return err == nil
}

// short trims a text and drops one that is too long to be real.
func short(s string, limit int) string {
	if s = strings.TrimSpace(s); len(s) > limit {
		return ""
	}
	return s
}
