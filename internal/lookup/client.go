package lookup

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	// DefaultBaseURL is the adsbdb API root.
	DefaultBaseURL = "https://api.adsbdb.com"
	// Timeout bounds one upstream request.
	Timeout = 5 * time.Second
	// MaxResponseSize bounds one upstream response.
	MaxResponseSize = 64 << 10

	userAgent = "flight-map/1.0"
)

// ErrNotFound means the provider does not know the key.
var ErrNotFound = errors.New("not found")

// RateLimitError means the provider refused the request with 429.
type RateLimitError struct {
	RetryAfter time.Duration
}

func (e *RateLimitError) Error() string { return "rate limited by upstream" }

// Provider fetches data for one key; *Client implements it.
type Provider interface {
	Aircraft(ctx context.Context, hex string) (Aircraft, error)
	Route(ctx context.Context, callsign string) (Route, error)
}

// Client is an adsbdb API client.
type Client struct {
	baseURL string
	http    *http.Client
}

// NewClient returns a Client. Empty or nil arguments select the defaults.
func NewClient(baseURL string, httpClient *http.Client) *Client {
	if baseURL == "" {
		baseURL = DefaultBaseURL
	}
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	return &Client{baseURL: strings.TrimSuffix(baseURL, "/"), http: httpClient}
}

// Aircraft implements Provider.
func (c *Client) Aircraft(ctx context.Context, hex string) (Aircraft, error) {
	var body struct {
		Aircraft *struct {
			Registration string `json:"registration"`
			Type         string `json:"type"`
			ICAOType     string `json:"icao_type"`
			Manufacturer string `json:"manufacturer"`
			Owner        string `json:"registered_owner"`
			Country      string `json:"registered_owner_country_name"`
		} `json:"aircraft"`
	}
	if err := c.get(ctx, "/v0/aircraft/"+url.PathEscape(hex), &body); err != nil {
		return Aircraft{}, err
	}
	if body.Aircraft == nil {
		return Aircraft{}, errors.New("adsbdb: response without aircraft")
	}
	return Aircraft(*body.Aircraft), nil
}

type apiAirport struct {
	IATA string `json:"iata_code"`
	ICAO string `json:"icao_code"`
	Name string `json:"name"`
	City string `json:"municipality"`
}

// Route implements Provider.
func (c *Client) Route(ctx context.Context, callsign string) (Route, error) {
	var body struct {
		Route *struct {
			Airline *struct {
				Name string `json:"name"`
			} `json:"airline"`
			Origin      *apiAirport `json:"origin"`
			Destination *apiAirport `json:"destination"`
		} `json:"flightroute"`
	}
	if err := c.get(ctx, "/v0/callsign/"+url.PathEscape(callsign), &body); err != nil {
		return Route{}, err
	}
	r := body.Route
	if r == nil || r.Origin == nil || r.Destination == nil {
		return Route{}, errors.New("adsbdb: response without flight route")
	}
	origin, destination := Airport(*r.Origin), Airport(*r.Destination)
	route := Route{Origin: &origin, Destination: &destination}
	if r.Airline != nil {
		route.Airline = r.Airline.Name
	}
	return route, nil
}

// get decodes the "response" member of a successful reply into out.
func (c *Client) get(ctx context.Context, path string, out any) (err error) {
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return fmt.Errorf("adsbdb request: %w", err)
	}
	req.Header.Set("User-Agent", userAgent)
	res, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("adsbdb request: %w", err)
	}
	defer func() {
		if cerr := res.Body.Close(); cerr != nil && err == nil {
			err = fmt.Errorf("adsbdb response: %w", cerr)
		}
	}()

	if res.StatusCode == http.StatusTooManyRequests {
		seconds, perr := strconv.Atoi(res.Header.Get("Retry-After"))
		if perr != nil || seconds < 0 {
			seconds = 0 // the caller's own backoff applies
		}
		return &RateLimitError{RetryAfter: time.Duration(seconds) * time.Second}
	}
	if res.StatusCode != http.StatusOK && res.StatusCode != http.StatusNotFound {
		return fmt.Errorf("adsbdb: status %d", res.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, MaxResponseSize+1))
	if err != nil {
		return fmt.Errorf("adsbdb response: %w", err)
	}
	if len(data) > MaxResponseSize {
		return errors.New("adsbdb: response too large")
	}
	var envelope struct {
		Response json.RawMessage `json:"response"`
	}
	if err := json.Unmarshal(data, &envelope); err != nil {
		return fmt.Errorf("adsbdb response (status %d): %w", res.StatusCode, err)
	}
	if res.StatusCode == http.StatusNotFound {
		// Only adsbdb's own "unknown ..." reply counts; other 404s are errors.
		var message string
		if err := json.Unmarshal(envelope.Response, &message); err != nil || !strings.HasPrefix(message, "unknown") {
			return errors.New("adsbdb: unexpected 404 response")
		}
		return ErrNotFound
	}
	if err := json.Unmarshal(envelope.Response, out); err != nil {
		return fmt.Errorf("adsbdb response: %w", err)
	}
	return nil
}
