package history

import "math"

// A single garbled reading must not become a flight's lowest or highest
// altitude. A value the aircraft could not have reached from the last accepted
// one counts only once later readings confirm it.
const (
	climbPerSecond = 10000.0 / 60 // ft
	altitudeSlack  = 500.0        // ft
	// confirmSeconds is how long messages must keep arriving with altitudes
	// that agree. The decoder repeats its last altitude, so seeing a value again
	// shows nothing by itself.
	confirmSeconds = 10
	// maxSilence between two messages still counts as arriving.
	maxSilence = 6
)

type reading struct {
	alt float64
	at  int64 // time of the message
}

// reaches reports whether an aircraft can get from r to next.
func (r reading) reaches(next reading) bool {
	return math.Abs(next.alt-r.alt) <= altitudeSlack+climbPerSecond*float64(max(next.at-r.at, 0))
}

// candidate is a run of readings that agree with each other but not with the
// accepted one.
type candidate struct {
	reading // the latest
	start   reading
	since   int64
	lo, hi  float64
}

type altitudeFilter struct {
	good *reading // the last accepted
	cand *candidate
	// opening is the run that began with the flight's first reading. It is used
	// until something is confirmed.
	opening *candidate
	// stored is set when the flight came from the database with altitudes.
	stored bool
}

// observeAltitude takes a reading into the flight's lowest and highest.
func (f *flightState) observeAltitude(alt float64, at int64) {
	next := reading{alt: alt, at: at}
	a := &f.altitude
	confirmed := a.good != nil || a.stored
	// A repeated candidate does not become believable by the time that passes.
	if a.good != nil && (a.cand == nil || alt != a.cand.alt) && a.good.reaches(next) {
		f.include(alt, alt)
		a.good, a.cand = &next, nil
		return
	}
	c := a.cand
	switch {
	case c == nil || !c.reaches(next):
		c = &candidate{start: next, since: at, lo: alt, hi: alt}
		a.cand = c
		if !confirmed && f.minAlt == noAltitude {
			a.opening = c
		}
	case alt == c.alt && at-c.at > maxSilence:
		c.since = at
	}
	c.reading, c.lo, c.hi = next, min(c.lo, alt), max(c.hi, alt)
	switch {
	case at-c.since >= confirmSeconds:
		if !confirmed {
			f.minAlt, f.maxAlt = noAltitude, noAltitude
			// The first readings count too if they lead up to these.
			if o := a.opening; o != nil && o != c && o.reaches(c.start) {
				f.include(o.lo, o.hi)
			}
		}
		f.include(c.lo, c.hi)
		a.good, a.cand, a.opening = &next, nil, nil
	case !confirmed && c == a.opening:
		f.minAlt, f.maxAlt = c.lo, c.hi
	}
}

func (f *flightState) include(lo, hi float64) {
	if f.minAlt == noAltitude || lo < f.minAlt {
		f.minAlt = lo
	}
	f.maxAlt = max(f.maxAlt, hi)
}
