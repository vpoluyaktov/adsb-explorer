package online

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"adsb-explorer/internal/aircraft"
)

// The OpenSky Network, the other source; see
// https://openskynetwork.github.io/opensky-api/rest.html.
const (
	OpenSkyName = "OpenSky"
	// OpenSkyFileName holds the credits used today. It is apart from FileName,
	// so that changing the source mixes no counts.
	OpenSkyFileName = "online-opensky.json"
	// OpenSkyCredits is the allowance of an account for a day.
	OpenSkyCredits = 4000

	openSkyAuthURL = "https://auth.opensky-network.org"
	openSkyAPIURL  = "https://opensky-network.org"
	tokenPath      = "/auth/realms/opensky-network/protocol/openid-connect/token"

	tokenLifetime = 1800 * time.Second
	tokenMargin   = 30 * time.Second

	feetPerMetre  = 3.28084
	knotsPerMS    = 1.943844
	feetMinPerMS  = 196.8504
	stateColumns  = 15
	hundredthsPer = 100
)

var errCredentials = errors.New("OpenSky refused the credentials")

// Box is the area OpenSky is asked for, in degrees.
type Box struct{ LatMin, LonMin, LatMax, LonMax float64 }

// OpenSkyBox covers the circle of radius nm around every position of the grid
// cell of the receiver, so it depends on the cell only and does not give the
// position away. ok is false near the poles and the 180 degree meridian, where
// one box cannot do that.
func OpenSkyBox(lat, lon float64, radius int) (box Box, ok bool) {
	gridLat := math.Round(lat/gridDegrees)*gridDegrees + 0
	gridLon := math.Round(lon/gridDegrees)*gridDegrees + 0
	// Half a percent for the difference between a sphere and the real Earth.
	angle := float64(radius) * 1.005 / earthRadiusNM
	south, north := gridLat-gridDegrees/2, gridLat+gridDegrees/2
	rad := math.Pi / 180
	// The circle is widest in longitude where it is nearest to a pole.
	ratio := math.Sin(angle) / math.Cos(math.Max(math.Abs(south), math.Abs(north))*rad)
	if math.Max(math.Abs(south), math.Abs(north))+angle/rad >= 90 || ratio >= 1 {
		return Box{}, false
	}
	wide := math.Asin(ratio) / rad
	down := func(v float64) float64 { return math.Floor(v*hundredthsPer) / hundredthsPer }
	up := func(v float64) float64 { return math.Ceil(v*hundredthsPer) / hundredthsPer }
	box = Box{
		LatMin: down(south - angle/rad), LonMin: down(gridLon - gridDegrees/2 - wide),
		LatMax: up(north + angle/rad), LonMax: up(gridLon + gridDegrees/2 + wide),
	}
	if box.LonMin < -180 || box.LonMax > 180 {
		return Box{}, false
	}
	return box, true
}

// Cost is the credits one request for the box takes.
func (b Box) Cost() int {
	switch area := (b.LatMax - b.LatMin) * (b.LonMax - b.LonMin); {
	case area <= 25:
		return 1
	case area <= 100:
		return 2
	case area <= 400:
		return 3
	}
	return 4
}

// OpenSkyOptions configures an OpenSky source. Empty URLs mean the real ones.
type OpenSkyOptions struct {
	AuthURL, APIURL        string
	ClientID, ClientSecret string
	Box                    Box
	Clock                  func() time.Time
}

// kept is the last known position of an aircraft.
type kept struct {
	aircraft Aircraft
	received time.Time
}

// OpenSky is the Source for the OpenSky Network. Its errors name neither URLs
// nor secrets.
type OpenSky struct {
	opts OpenSkyOptions
	http *http.Client

	mu        sync.Mutex
	token     string
	expires   time.Time
	last      map[string]kept
	remaining int
	reported  bool // the last answer named the remaining credits
}

// NewOpenSky returns a source that asks for opts.Box.
func NewOpenSky(opts OpenSkyOptions) *OpenSky {
	if opts.AuthURL == "" {
		opts.AuthURL = openSkyAuthURL
	}
	if opts.APIURL == "" {
		opts.APIURL = openSkyAPIURL
	}
	opts.AuthURL, opts.APIURL = strings.TrimSuffix(opts.AuthURL, "/"), strings.TrimSuffix(opts.APIURL, "/")
	if opts.Clock == nil {
		opts.Clock = time.Now
	}
	return &OpenSky{opts: opts, http: newHTTPClient(), last: map[string]kept{}}
}

// Remaining reports the credits left, if the last answer said.
func (o *OpenSky) Remaining() (int, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.remaining, o.reported
}

// Aircraft implements Source. The area is the box, whatever is passed: the
// widened circle meant for adsb.lol is not what OpenSky takes.
func (o *OpenSky) Aircraft(ctx context.Context, _, _ float64, _ int) ([]Aircraft, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.reported = false
	res, err := o.states(ctx)
	if err == nil && res.StatusCode == http.StatusUnauthorized {
		discard(res)
		o.token = ""
		if res, err = o.states(ctx); err == nil && res.StatusCode == http.StatusUnauthorized {
			discard(res)
			o.token = ""
			return nil, errCredentials
		}
	}
	if err != nil {
		return nil, err
	}
	defer discard(res)
	switch {
	case res.StatusCode == http.StatusTooManyRequests:
		wait := res.Header.Get("X-Rate-Limit-Retry-After-Seconds")
		if wait == "" {
			wait = res.Header.Get("Retry-After")
		}
		return nil, tooMany{after: retryAfter(wait, o.opts.Clock())}
	case res.StatusCode != http.StatusOK:
		return nil, statusError(res.StatusCode)
	}
	if n, err := strconv.Atoi(res.Header.Get("X-Rate-Limit-Remaining")); err == nil && n >= 0 {
		o.remaining, o.reported = n, true
	}
	data, err := readBody(res)
	if err != nil {
		return nil, err
	}
	return o.parse(data)
}

func discard(res *http.Response) {
	// Nothing is left to do about a failed close of a read body.
	_ = res.Body.Close()
}

func (o *OpenSky) states(ctx context.Context) (*http.Response, error) {
	if err := o.authorize(ctx); err != nil {
		return nil, err
	}
	degrees := func(v float64) string { return strconv.FormatFloat(v, 'f', 2, 64) }
	query := url.Values{
		"lamin": {degrees(o.opts.Box.LatMin)}, "lomin": {degrees(o.opts.Box.LonMin)},
		"lamax": {degrees(o.opts.Box.LatMax)}, "lomax": {degrees(o.opts.Box.LonMax)},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, o.opts.APIURL+"/api/states/all?"+query.Encode(), nil)
	if err != nil {
		return nil, errUnreachable
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+o.token)
	res, err := o.http.Do(req)
	if err != nil {
		return nil, errUnreachable
	}
	return res, nil
}

// authorize gets a token unless the one at hand is still good.
func (o *OpenSky) authorize(ctx context.Context) error {
	now := o.opts.Clock()
	if o.token != "" && now.Before(o.expires) {
		return nil
	}
	form := url.Values{
		"grant_type": {"client_credentials"},
		"client_id":  {o.opts.ClientID}, "client_secret": {o.opts.ClientSecret},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, o.opts.AuthURL+tokenPath, strings.NewReader(form.Encode()))
	if err != nil {
		return errUnreachable
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := o.http.Do(req)
	if err != nil {
		return errUnreachable
	}
	defer discard(res)
	switch res.StatusCode {
	case http.StatusOK:
	case http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden:
		return errCredentials
	case http.StatusTooManyRequests:
		return tooMany{after: retryAfter(res.Header.Get("Retry-After"), now)}
	default:
		return statusError(res.StatusCode)
	}
	data, err := readBody(res)
	if err != nil {
		return err
	}
	var answer struct {
		Token   string `json:"access_token"`
		Expires int    `json:"expires_in"`
	}
	if err := json.Unmarshal(data, &answer); err != nil || answer.Token == "" {
		return errAnswer
	}
	lifetime := tokenLifetime
	if answer.Expires > 0 {
		lifetime = time.Duration(min(answer.Expires, 86400)) * time.Second
	}
	o.token, o.expires = answer.Token, now.Add(lifetime-tokenMargin)
	return nil
}

func readBody(res *http.Response) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(res.Body, maxResponse+1))
	if err != nil || len(data) > maxResponse {
		return nil, errAnswer
	}
	return data, nil
}

// state is one usable row of an answer.
type state struct {
	aircraft Aircraft
	position bool
	onGround bool
}

// parse reads an answer and adds the aircraft OpenSky has just stopped giving a
// position for, which it does after 15 s. Without them they would flicker.
func (o *OpenSky) parse(data []byte) ([]Aircraft, error) {
	var doc struct {
		Time   *float64          `json:"time"`
		States []json.RawMessage `json:"states"`
	}
	if err := json.Unmarshal(data, &doc); err != nil || doc.Time == nil {
		return nil, errAnswer
	}
	now := o.opts.Clock()
	current := map[string]kept{}
	seen := map[string]*float64{}
	for _, row := range doc.States {
		s, ok := parseState(row, *doc.Time)
		switch {
		case !ok:
		case s.onGround:
			delete(o.last, s.aircraft.Hex)
		case s.position:
			current[s.aircraft.Hex] = kept{s.aircraft, now}
		default:
			seen[s.aircraft.Hex] = s.aircraft.Seen
		}
	}
	out := make([]Aircraft, 0, len(current))
	for _, k := range current {
		out = append(out, k.aircraft)
	}
	for hex, k := range o.last {
		if _, ok := current[hex]; ok {
			continue
		}
		a := k.aircraft
		elapsed := now.Sub(k.received)
		a.SeenPos = seconds(a.SeenPos, elapsed)
		if a.SeenPos > maxAgeSeconds {
			continue
		}
		if newer := seen[hex]; newer != nil {
			a.Seen = newer
		} else if a.Seen != nil {
			aged := seconds(*a.Seen, elapsed)
			a.Seen = &aged
		}
		current[hex] = k
		out = append(out, a)
	}
	o.last = current
	return out, nil
}

// parseState reports ok for a row with a usable address. A row with a position
// has passed the same limits as those of adsb.lol.
func parseState(row json.RawMessage, now float64) (state, bool) {
	var columns []json.RawMessage
	if err := json.Unmarshal(row, &columns); err != nil || len(columns) < stateColumns {
		return state{}, false
	}
	var hex, callsign, squawk *string
	var positionAt, contactAt, lon, lat, altitude, speed, track, rate *float64
	var ground *bool
	for index, target := range map[int]any{
		0: &hex, 1: &callsign, 3: &positionAt, 4: &contactAt, 5: &lon, 6: &lat, 7: &altitude,
		8: &ground, 9: &speed, 10: &track, 11: &rate, 14: &squawk,
	} {
		if err := json.Unmarshal(columns[index], target); err != nil {
			return state{}, false
		}
	}
	if hex == nil {
		return state{}, false
	}
	s := state{aircraft: Aircraft{Hex: strings.ToLower(strings.TrimSpace(*hex))}, onGround: ground != nil && *ground}
	a := &s.aircraft
	if !validHex(a.Hex) || a.Hex == "000000" {
		return state{}, false
	}
	age := func(at *float64) *float64 {
		if at == nil {
			return nil
		}
		v := math.Max(0, now-*at)
		return &v
	}
	a.Seen = age(contactAt)
	converted := func(v *float64, factor float64) *float64 {
		if v == nil {
			return nil
		}
		w := math.Round(*v * factor)
		return &w
	}
	a.Altitude = converted(altitude, feetPerMetre)
	if s.onGround {
		return s, true
	}
	seenPos := age(positionAt)
	if lat == nil || lon == nil || seenPos == nil {
		return s, true
	}
	if !within(lat, -90, 90) || !within(lon, -180, 180) || !within(seenPos, 0, maxAgeSeconds) ||
		!within(a.Seen, 0, maxAgeSeconds) || !within(a.Altitude, -2000, 100_000) {
		return state{}, false
	}
	a.Lat, a.Lon, a.SeenPos, s.position = *lat, *lon, *seenPos, true
	if callsign != nil {
		a.Flight = aircraft.Callsign(short(*callsign, 8))
	}
	if squawk != nil {
		a.Squawk = short(*squawk, 4)
	}
	// An impossible extra value is left out; the aircraft is still there.
	if v := converted(speed, knotsPerMS); within(v, 0, 3000) {
		a.Speed = v
	}
	if within(track, 0, 360) && track != nil {
		whole := math.Round(*track)
		a.Track = &whole
	}
	if v := converted(rate, feetMinPerMS); within(v, -60_000, 60_000) {
		a.VertRate = v
	}
	return s, true
}
