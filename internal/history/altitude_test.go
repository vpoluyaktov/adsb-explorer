package history_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"adsb-explorer/internal/history"
)

// step is some snapshots, one per second, that show alt. heard says whether the
// aircraft keeps sending; if not, the decoder repeats what it last had.
type step struct {
	seconds int
	alt     float64
	silent  bool
}

const ground = -1e9

func play(r *rig, steps []step) {
	quiet := 0.0
	for _, s := range steps {
		for range s.seconds {
			a := north("a1", 10)
			if s.alt == ground {
				a.OnGround = true
			} else {
				a.Altitude = ptr(s.alt)
			}
			quiet++
			if !s.silent {
				quiet = 0
			}
			a.Seen = ptr(quiet)
			r.after(time.Second, a)
		}
	}
}

func say(alt float64) step { return step{seconds: 1, alt: alt} }

func TestGarbledAltitudes(t *testing.T) {
	t.Parallel()
	early := []step{say(4725), say(4675), say(4625), say(4575), say(4525)}
	descent := append([]step{{seconds: 12, alt: 4725}}, early...)
	join := func(parts ...[]step) (out []step) {
		for _, p := range parts {
			out = append(out, p...)
		}
		return out
	}
	one := func(s ...step) []step { return s }
	for _, tt := range []struct {
		name     string
		steps    []step
		min, max float64
	}{
		{"spike up", join(descent, one(step{seconds: 4, alt: 24300}, say(4475), step{seconds: 15, alt: 4425})), 4425, 4725},
		{"spike before anything is confirmed", join(early, one(step{seconds: 4, alt: 24300}, say(4475), step{seconds: 15, alt: 4425})), 4425, 4725},
		{"spike down", join(descent, one(step{seconds: 4, alt: 100}, say(4475))), 4475, 4725},
		{"two different spikes", join(descent, one(say(118700), say(24300), say(4475))), 4475, 4725},
		{"spike first", join(one(say(24300)), descent, one(step{seconds: 12, alt: 4500})), 4500, 4725},
		{"spike first, shortly", join(one(say(24300)), early), 24300, 24300},
		{"spike before silence", join(descent, one(say(24300), step{seconds: 200, alt: 24300, silent: true})), 4525, 4725},
		{"one message long after a spike", join(descent, one(say(24300), step{seconds: 60, alt: 24300, silent: true}, say(24300))), 4525, 4725},
		{"real fast climb", one(say(3000), step{seconds: 12, alt: 3000}, say(3150), say(3300), say(3450), say(3600)), 3000, 3600},
		{"real fast descent", one(step{seconds: 12, alt: 9000}, say(8850), say(8700), say(8550)), 8550, 9000},
		{"a real jump that stays", join(descent, one(say(12000), say(12025), step{seconds: 11, alt: 12050})), 4525, 12050},
		{"after a long gap", join(descent, one(step{seconds: 120, alt: 4525, silent: true}, say(19000))), 4525, 19000},
		{"on the ground after landing", one(step{seconds: 12, alt: 900}, say(600), say(400), say(200), step{seconds: 12, alt: ground}), 0, 900},
		{"ground at a high airport", one(step{seconds: 12, alt: 5600}, step{seconds: 12, alt: ground}), 0, 5600},
		{"level", one(step{seconds: 30, alt: 35000}), 35000, 35000},
		{"only one reading", one(say(7000)), 7000, 7000},
		{"short and never confirmed", one(say(3000), say(3100)), 3000, 3100},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r := open(t)
			play(r, tt.steps)
			r.flush()
			if f := r.flights()[0]; f.MinAlt != tt.min || f.MaxAlt != tt.max {
				t.Errorf("%v to %v ft, want %v to %v", f.MinAlt, f.MaxAlt, tt.min, tt.max)
			}
		})
	}
}

func TestGarbledAltitudeAfterARestart(t *testing.T) {
	t.Parallel()
	r := open(t)
	play(r, []step{{seconds: 12, alt: 4000}})
	if err := r.s.Close(); err != nil {
		t.Fatal(err)
	}
	r.now = r.now.Add(time.Minute)
	r.reopen()
	play(r, []step{say(24300)})
	r.flush()
	if f := r.flights()[0]; f.MinAlt != 4000 || f.MaxAlt != 4000 {
		t.Errorf("a spike right after the restart: %v to %v", f.MinAlt, f.MaxAlt)
	}
	play(r, []step{{seconds: 12, alt: 4600}})
	r.flush()
	if f := r.flights()[0]; f.MinAlt != 4000 || f.MaxAlt != 4600 {
		t.Errorf("continued: %v to %v", f.MinAlt, f.MaxAlt)
	}
}

func TestRepairAltitudes(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r := open(t)
	// A track with one garbled point, stored with a wrong maximum.
	for i, alt := range []float64{4725, 4600, 24300, 4400, 4300} {
		a := north("a1", 10+float64(i))
		a.Altitude = ptr(alt)
		r.after(10*time.Second, a)
	}
	r.after(10*time.Second, north("b2", 1)) // no altitude
	r.flush()
	if _, err := r.db().Exec("UPDATE flights SET max_alt = 24300 WHERE hex = 'a1'"); err != nil {
		t.Fatal(err)
	}
	later := r.now.Add(time.Hour)
	// Ids follow no particular order among flights written together.
	var id, bare int64
	for hex, target := range map[string]*int64{"a1": &id, "b2": &bare} {
		if err := r.db().QueryRow("SELECT id FROM flights WHERE hex = ?", hex).Scan(target); err != nil {
			t.Fatal(err)
		}
	}
	dir := filepath.Dir(r.path)
	copies := func() int {
		found, err := filepath.Glob(filepath.Join(dir, "history-before-repair-*"))
		if err != nil {
			t.Fatal(err)
		}
		return len(found)
	}

	if _, _, err := history.RepairAltitudes(ctx, r.path, []int64{id}, later); !errors.Is(err, history.ErrInUse) {
		t.Errorf("while open: %v", err)
	}
	if err := r.s.Close(); err != nil {
		t.Fatal(err)
	}
	for name, tt := range map[string]struct {
		ids []int64
		now time.Time
	}{
		"unknown":         {[]int64{id, 99}, later},
		"no altitudes":    {[]int64{id, bare}, later},
		"still recording": {[]int64{id}, r.now.Add(time.Minute)},
	} {
		if _, backup, err := history.RepairAltitudes(ctx, r.path, tt.ids, tt.now); err == nil || backup != "" {
			t.Errorf("%s: %q %v", name, backup, err)
		}
	}
	if _, _, err := history.RepairAltitudes(ctx, filepath.Join(dir, "absent.db"), []int64{id}, later); err == nil {
		t.Error("a database that does not exist")
	}
	if copies() != 0 {
		t.Error("a copy was made for a refused repair")
	}

	repairs, backup, err := history.RepairAltitudes(ctx, r.path, []int64{id}, later)
	if err != nil {
		t.Fatal(err)
	}
	got := repairs[0]
	if *got.OldMax != 24300 || *got.NewMax != 4725 || *got.NewMin != 4300 {
		t.Errorf("%v %v -> %v %v", *got.OldMin, *got.OldMax, *got.NewMin, *got.NewMax)
	}
	info, err := os.Stat(backup)
	if err != nil || info.Mode().Perm() != 0o600 || copies() != 1 {
		t.Errorf("copy %q: %v", backup, err)
	}
	// The same second again: the copy is never overwritten.
	if _, _, err := history.RepairAltitudes(ctx, r.path, []int64{id}, later); err == nil || copies() != 1 {
		t.Errorf("second run: %v", err)
	}
	r.reopen()
	if f := r.flights()[0]; f.MaxAlt != 4725 || f.MinAlt != 4300 {
		t.Errorf("stored %+v", f)
	}
}
