package feed_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"adsb-explorer/internal/aircraft"
	"adsb-explorer/internal/decoder"
	"adsb-explorer/internal/feed"
)

func TestDecoderStateInSnapshot(t *testing.T) {
	for _, state := range []decoder.State{
		decoder.StateRunning, decoder.StateStopped, decoder.StateStarting, decoder.StateFailed, decoder.StateUnknown,
	} {
		f := feed.New(&source{err: errors.New("no file")}, feed.Options{
			Logger: quiet(), DecoderState: func() decoder.State { return state },
		})
		f.Poll(context.Background())
		got := f.Snapshot().Decoder
		wantError := "no file"
		if state == decoder.StateStopped {
			wantError = ""
		}
		if got.OK || got.State != state || got.Error != wantError {
			t.Errorf("%s: %+v", state, got)
		}
	}
}

func TestStoppedIsNotLoggedAsAFault(t *testing.T) {
	var logs bytes.Buffer
	state := decoder.StateRunning
	src := &source{}
	now := func() time.Time { return t0 }
	f := feed.New(src, feed.Options{
		Clock: now, Logger: slog.New(slog.NewTextHandler(&logs, nil)),
		DecoderState: func() decoder.State { return state },
	})
	poll := func(s decoder.State, err error) string {
		logs.Reset()
		state = s
		src.set(aircraft.Frame{Now: t0}, err)
		f.Poll(context.Background())
		f.Poll(context.Background())
		return logs.String()
	}
	gone := errors.New("no file")

	poll(decoder.StateRunning, nil)
	if got := poll(decoder.StateStopped, gone); strings.Count(got, "\n") != 1 || strings.Contains(got, "level=WARN") {
		t.Errorf("stopping: %q", got)
	}
	// Coming back without data is a fault again.
	if got := poll(decoder.StateStarting, gone); strings.Count(got, "\n") != 1 || !strings.Contains(got, "level=WARN") {
		t.Errorf("starting: %q", got)
	}
}
