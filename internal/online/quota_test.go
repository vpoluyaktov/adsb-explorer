package online

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var midnight = time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)

func wantQuota(t *testing.T, got Response, limit, left int, resets time.Time) {
	t.Helper()
	if got.Quota == nil || got.Quota.Limit != limit || got.Quota.Left != left || !got.Quota.Resets.Equal(resets) {
		t.Errorf("state %s: quota %+v, want %d of %d until %v", got.State, got.Quota, left, limit, resets)
	}
}

func TestQuotaInTheAnswer(t *testing.T) {
	t.Parallel()
	r := newRig(t, 3)
	// The first answer already counts its own request.
	first := r.Get(t.Context())
	wantQuota(t, first, 3, 2, midnight)
	data, err := json.Marshal(first.Quota)
	if err != nil || string(data) != `{"limit":3,"left":2,"resets":"2026-01-02T00:00:00Z"}` {
		t.Errorf("%s %v", data, err)
	}
	r.fetches.Wait()

	// Reading costs neither a request nor a write.
	path := filepath.Join(r.opts.DataDir, FileName)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	wantQuota(t, r.get(), 3, 2, midnight)
	if _, err := os.Stat(path); !os.IsNotExist(err) || r.src.calls.Load() != 1 {
		t.Errorf("%d requests, file: %v", r.src.calls.Load(), err)
	}

	for range 2 {
		r.clock.add(time.Minute)
		r.get()
	}
	got := r.get()
	wantQuota(t, got, 3, 0, midnight)
	if got.State != StateLimit || !got.Resumes.Equal(*got.Quota.Resets) {
		t.Errorf("%+v", got)
	}

	// A new day reads as full, even before anything starts a request.
	r.clock.add(24 * time.Hour)
	r.mu.Lock()
	next := r.answer(r.clock.Now())
	r.mu.Unlock()
	wantQuota(t, next, 3, 3, midnight.Add(24*time.Hour))
	if next.State != StateOK {
		t.Errorf("%+v", next)
	}
	wantQuota(t, r.get(), 3, 2, midnight.Add(24*time.Hour))

	// A lower limit than what was used is not a negative rest.
	r.opts.DailyLimit = 1
	r.restart(false)
	r.count.Used = 5
	wantQuota(t, r.get(), 1, 0, midnight.Add(24*time.Hour))
}

func TestQuotaAfterTooMany(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name   string
		after  time.Duration
		resets time.Time
	}{
		{"within the day", time.Hour, midnight},
		{"beyond the day", 20 * time.Hour, t0.Add(20 * time.Hour)},
	} {
		r := newRig(t, 500)
		r.src.set(tooMany{after: tt.after})
		got := r.get()
		wantQuota(t, got, 500, 0, tt.resets)
		if got.State != StateLimit || !got.Resumes.Equal(t0.Add(tt.after)) {
			t.Errorf("%s: %+v", tt.name, got)
		}
		r.src.set(nil)
		if tt.after > 12*time.Hour {
			r.clock.add(13 * time.Hour) // past midnight, still told to wait
			got = r.get()
			wantQuota(t, got, 500, 0, tt.resets)
			if got.State != StateLimit || r.src.calls.Load() != 1 {
				t.Errorf("%s after midnight: %+v, %d requests", tt.name, got, r.src.calls.Load())
			}
		}
		r.clock.add(t0.Add(tt.after).Sub(r.clock.Now()))
		if got = r.get(); got.State != StateOK || got.Quota.Left == 0 {
			t.Errorf("%s afterwards: %+v %+v", tt.name, got, got.Quota)
		}
	}
}

func TestNoQuotaWhenOff(t *testing.T) {
	t.Parallel()
	data, err := json.Marshal(Off(t0))
	if err != nil || strings.Contains(string(data), "quota") {
		t.Errorf("%s %v", data, err)
	}
}
