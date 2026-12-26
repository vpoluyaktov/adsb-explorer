package history

import (
	"adsb-explorer/internal/aircraft"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"adsb-explorer/internal/feed"
)

// Sort orders, all descending.
const (
	SortTime     = "time"
	SortDistance = "distance"
	SortAltitude = "altitude"
)

const (
	// DefaultLimit and MaxLimit bound the flights in one page.
	DefaultLimit = 50
	MaxLimit     = 200

	maxSearchLength = 32
)

var (
	// ErrBadQuery means a search parameter is invalid.
	ErrBadQuery = errors.New("invalid query")
	// ErrNotFound means there is no such flight.
	ErrNotFound = errors.New("flight not found")

	sortColumns = map[string]string{SortTime: "first", SortDistance: "max_nm", SortAltitude: "max_alt"}
)

// Query selects flights. The zero value lists the newest.
type Query struct {
	// Search matches the beginning of callsign, hex or registration.
	Search string
	// From and To bound a period that matching flights overlap, both inclusive.
	From, To       time.Time
	MinAlt, MaxAlt *float64
	MinNM          *float64
	Emergency      bool
	Sort           string
	Cursor         string
	Limit          int
}

// ParseQuery reads the parameters of GET /api/flights. Dates without a time
// are days in zone, nil meaning local time.
func ParseQuery(values url.Values, zone *time.Location) (Query, error) {
	if zone == nil {
		zone = time.Local
	}
	q := Query{Search: values.Get("q"), Sort: values.Get("sort"), Cursor: values.Get("cursor"), Limit: DefaultLimit}
	if utf8.RuneCountInString(q.Search) > maxSearchLength {
		return Query{}, fmt.Errorf("%w: q is too long", ErrBadQuery)
	}
	if q.Sort == "" {
		q.Sort = SortTime
	}
	if _, ok := sortColumns[q.Sort]; !ok {
		return Query{}, fmt.Errorf("%w: sort", ErrBadQuery)
	}

	var err error
	if q.From, err = parseBound(values.Get("from"), zone, false); err != nil {
		return Query{}, fmt.Errorf("%w: from", ErrBadQuery)
	}
	if q.To, err = parseBound(values.Get("to"), zone, true); err != nil {
		return Query{}, fmt.Errorf("%w: to", ErrBadQuery)
	}
	for name, target := range map[string]**float64{"min_alt": &q.MinAlt, "max_alt": &q.MaxAlt, "min_nm": &q.MinNM} {
		text := values.Get(name)
		if text == "" {
			continue
		}
		v, err := strconv.ParseFloat(text, 64)
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
			return Query{}, fmt.Errorf("%w: %s", ErrBadQuery, name)
		}
		*target = &v
	}
	switch values.Get("emergency") {
	case "", "0":
	case "1":
		q.Emergency = true
	default:
		return Query{}, fmt.Errorf("%w: emergency", ErrBadQuery)
	}
	if text := values.Get("limit"); text != "" {
		n, err := strconv.Atoi(text)
		if err != nil || n < 1 || n > MaxLimit {
			return Query{}, fmt.Errorf("%w: limit", ErrBadQuery)
		}
		q.Limit = n
	}
	if q.Cursor != "" {
		if _, _, err := decodeCursor(q.Cursor, q.Sort); err != nil {
			return Query{}, err
		}
	}
	return q, nil
}

func parseBound(text string, zone *time.Location, end bool) (time.Time, error) {
	if text == "" {
		return time.Time{}, nil
	}
	if day, err := time.Parse(dayLayout, text); err == nil {
		if end {
			return dayStart(day.AddDate(0, 0, 1), zone).Add(-time.Second), nil
		}
		return dayStart(day, zone), nil
	}
	return time.Parse(time.RFC3339, text)
}

// dayStart returns the first second of a calendar day, given as midnight UTC,
// in zone. Daylight saving can skip midnight, where time.Date may answer with an
// instant of the previous day.
func dayStart(day time.Time, zone *time.Location) time.Time {
	const reach = 36 * time.Hour // more than any offset from UTC
	from, name := day.Add(-reach), day.Format(dayLayout)
	seconds := sort.Search(int(2*reach/time.Second), func(i int) bool {
		return from.Add(time.Duration(i)*time.Second).In(zone).Format(dayLayout) >= name
	})
	return from.Add(time.Duration(seconds) * time.Second).In(zone)
}

// A cursor holds the sort key and id of the last flight of a page.
func encodeCursor(order string, key float64, id int64) string {
	text := order + " " + strconv.FormatFloat(key, 'g', -1, 64) + " " + strconv.FormatInt(id, 10)
	return base64.RawURLEncoding.EncodeToString([]byte(text))
}

func decodeCursor(cursor, order string) (key float64, id int64, err error) {
	bad := fmt.Errorf("%w: cursor", ErrBadQuery)
	text, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return 0, 0, bad
	}
	parts := strings.Split(string(text), " ")
	if len(parts) != 3 || parts[0] != order {
		return 0, 0, bad
	}
	key, kerr := strconv.ParseFloat(parts[1], 64)
	id, ierr := strconv.ParseInt(parts[2], 10, 64)
	if kerr != nil || ierr != nil || math.IsNaN(key) || math.IsInf(key, 0) {
		return 0, 0, bad
	}
	return key, id, nil
}

// Flight is one recorded flight. Nil and empty fields are unknown.
type Flight struct {
	ID           int64     `json:"id"`
	Hex          string    `json:"hex"`
	Flight       string    `json:"flight,omitempty"`
	Registration string    `json:"registration,omitempty"`
	Type         string    `json:"type,omitempty"`
	First        time.Time `json:"first"`
	Last         time.Time `json:"last"`
	MinAlt       *float64  `json:"min_alt,omitempty"`
	MaxAlt       *float64  `json:"max_alt,omitempty"`
	MinNM        *float64  `json:"min_nm,omitempty"`
	MaxNM        *float64  `json:"max_nm,omitempty"`
	Emergency    string    `json:"emergency"`
	Points       int       `json:"points"`
}

// Page is one page of search results.
type Page struct {
	// Flights is never nil.
	Flights []Flight `json:"flights"`
	// Next is the cursor of the following page, empty on the last one.
	Next      string `json:"next"`
	Recording bool   `json:"recording"`
}

// FlightTrack is a flight with its track.
type FlightTrack struct {
	Flight
	Track []feed.Point `json:"track"`
}

const selectFlights = `SELECT f.id, f.hex, f.flight, f.first, f.last, f.min_alt, f.max_alt, f.min_nm, f.max_nm,
	f.emergency, f.points, c.data
	FROM flights f LEFT JOIN aircraft_cache c ON c.hex = f.hex`

// searchSQL builds the statement for q. maxDuration is the longest flight in
// seconds, which bounds how far before From an overlapping flight can start.
func searchSQL(q Query, maxDuration int64) (string, []any, error) {
	order := q.Sort
	if order == "" {
		order = SortTime
	}
	column, ok := sortColumns[order]
	if !ok {
		return "", nil, fmt.Errorf("%w: sort", ErrBadQuery)
	}
	var where []string
	var args []any
	add := func(condition string, values ...any) {
		where = append(where, condition)
		args = append(args, values...)
	}

	if key := searchKey(q.Search); key != "" {
		// Ranges rather than LIKE: indexed, and input cannot hold wildcards.
		end := func(prefix string) string { return prefix + string(utf8.MaxRune) }
		hex := strings.ToLower(key)
		add(`f.id IN (
			SELECT id FROM flights WHERE call_key >= ? AND call_key < ? AND trim(call_key, '0') <> ''
			UNION SELECT id FROM flights WHERE hex >= ? AND hex < ?
			UNION SELECT r.id FROM aircraft_cache a CROSS JOIN flights r ON r.hex = a.hex
				WHERE a.reg_key >= ? AND a.reg_key < ?)`,
			key, end(key), hex, end(hex), key, end(key))
	}
	if !q.From.IsZero() {
		add("f.last >= ? AND f.first >= ?", q.From.Unix(), q.From.Unix()-maxDuration)
	}
	if !q.To.IsZero() {
		add("f.first <= ?", q.To.Unix())
	}
	if q.MinAlt != nil {
		add("f.max_alt >= ? AND f.max_alt > ?", *q.MinAlt, noAltitude)
	}
	if q.MaxAlt != nil {
		add("f.min_alt <= ? AND f.min_alt > ?", *q.MaxAlt, noAltitude)
	}
	if q.MinNM != nil {
		add("f.max_nm >= ? AND f.max_nm > ?", *q.MinNM, noDistance)
	}
	if q.Emergency {
		add("f.emergency <> ''")
	}
	if q.Cursor != "" {
		key, id, err := decodeCursor(q.Cursor, order)
		if err != nil {
			return "", nil, err
		}
		add("(f."+column+", f.id) < (?, ?)", key, id)
	}

	statement := selectFlights
	if len(where) > 0 {
		statement += " WHERE " + strings.Join(where, " AND ")
	}
	statement += " ORDER BY f." + column + " DESC, f.id DESC LIMIT ?"
	limit := q.Limit
	if limit <= 0 || limit > MaxLimit {
		limit = DefaultLimit
	}
	// One extra row shows whether there is a following page.
	return statement, append(args, limit+1), nil
}

const maxDurationSQL = "SELECT COALESCE(MAX(last - first), 0) FROM flights"

// Search returns one page of flights.
func (s *Store) Search(ctx context.Context, q Query) (Page, error) {
	var maxDuration int64
	if !q.From.IsZero() {
		if err := s.db.QueryRowContext(ctx, maxDurationSQL).Scan(&maxDuration); err != nil {
			return Page{}, fmt.Errorf("search flights: %w", err)
		}
	}
	statement, args, err := searchSQL(q, maxDuration)
	if err != nil {
		return Page{}, err
	}
	flights, err := s.queryFlights(ctx, statement, args...)
	if err != nil {
		return Page{}, fmt.Errorf("search flights: %w", err)
	}

	page := Page{Flights: flights, Recording: s.Recording()}
	limit := args[len(args)-1].(int) - 1
	if len(flights) > limit {
		page.Flights = flights[:limit]
		last := page.Flights[limit-1]
		order, key := SortTime, float64(last.First.Unix())
		switch q.Sort {
		case SortDistance:
			order, key = q.Sort, valueOr(last.MaxNM, noDistance)
		case SortAltitude:
			order, key = q.Sort, valueOr(last.MaxAlt, noAltitude)
		}
		page.Next = encodeCursor(order, key, last.ID)
	}
	return page, nil
}

// Flight returns one flight with its track, or ErrNotFound.
func (s *Store) Flight(ctx context.Context, id int64) (FlightTrack, error) {
	flights, err := s.queryFlights(ctx, selectFlights+" WHERE f.id = ?", id)
	if err != nil {
		return FlightTrack{}, fmt.Errorf("read flight %d: %w", id, err)
	}
	if len(flights) == 0 {
		return FlightTrack{}, ErrNotFound
	}
	track, err := s.Track(ctx, id)
	if err != nil {
		return FlightTrack{}, err
	}
	return FlightTrack{Flight: flights[0], Track: track}, nil
}

func (s *Store) queryFlights(ctx context.Context, statement string, args ...any) (flights []Flight, err error) {
	rows, err := s.db.QueryContext(ctx, statement, args...)
	if err != nil {
		return nil, err
	}
	defer func() {
		if cerr := rows.Close(); cerr != nil && err == nil {
			err = cerr
		}
	}()

	flights = []Flight{}
	for rows.Next() {
		var f Flight
		var first, last int64
		var minAlt, maxAlt, minNM, maxNM float64
		var cached sql.RawBytes
		if err := rows.Scan(&f.ID, &f.Hex, &f.Flight, &first, &last, &minAlt, &maxAlt, &minNM, &maxNM,
			&f.Emergency, &f.Points, &cached); err != nil {
			return nil, err
		}
		// Stored before placeholders counted as missing.
		f.Flight = aircraft.Callsign(f.Flight)
		f.First, f.Last = time.Unix(first, 0).UTC(), time.Unix(last, 0).UTC()
		f.MinAlt, f.MaxAlt = known(minAlt, noAltitude), known(maxAlt, noAltitude)
		f.MinNM, f.MaxNM = known(minNM, noDistance), known(maxNM, noDistance)
		if len(cached) > 0 {
			var a cachedAircraft
			// A damaged cache entry only costs the registration and type.
			if err := json.Unmarshal(cached, &a); err == nil {
				f.Registration, f.Type = a.Registration, a.ICAOType
			}
		}
		flights = append(flights, f)
	}
	return flights, rows.Err()
}

func known(v, unknown float64) *float64 {
	if v == unknown {
		return nil
	}
	return &v
}

func valueOr(v *float64, fallback float64) float64 {
	if v == nil {
		return fallback
	}
	return *v
}
