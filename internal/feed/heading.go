package feed

import (
	"math"
	"time"

	"adsb-explorer/internal/aircraft"
)

// The decoder keeps reporting a track for up to 70 s after the last velocity
// message and does not say how old it is, while the position may be fresh. A
// change of the track or ground speed, which arrive in that message, is the
// only proof that one was just received.
const (
	// headingMaxAge is how far the last such proof may be from the position.
	headingMaxAge = 5 * time.Second
	// maxFrameStep is the longest time between frames over which a change still
	// dates the message.
	maxFrameStep = 5 * time.Second
)

type velocity struct {
	track, speed *float64
	// changed is when a change was last noticed; zero if never.
	changed time.Time
}

// markHeadings sets CurrentTrack where the reported track is current.
func (f *Feed) markHeadings(frameNow time.Time, list []aircraft.Aircraft) {
	f.mu.Lock()
	defer f.mu.Unlock()
	step := frameNow.Sub(f.velocitiesAt)
	continuous := step >= 0 && step <= maxFrameStep
	next := make(map[string]velocity, len(list))
	for i := range list {
		a := &list[i]
		v := velocity{track: a.Track, speed: a.Speed}
		if old, ok := f.velocities[a.Hex]; ok && continuous {
			v.changed = old.changed
			// A value that vanished has expired; that is not a message.
			if differs(a.Track, old.track) || differs(a.Speed, old.speed) {
				v.changed = frameNow
			}
		}
		next[a.Hex] = v

		if a.Track == nil || a.OnGround || a.Lat == nil || a.Lon == nil || v.changed.IsZero() {
			continue
		}
		at := frameNow
		if a.SeenPos != nil {
			at = at.Add(-time.Duration(*a.SeenPos * float64(time.Second)))
		}
		if at.Sub(v.changed).Abs() <= headingMaxAge {
			degrees := (int(math.Round(*a.Track))%360 + 360) % 360
			a.CurrentTrack = &degrees
		}
	}
	f.velocities, f.velocitiesAt = next, frameNow
}

func differs(now, before *float64) bool {
	return now != nil && (before == nil || *now != *before)
}
