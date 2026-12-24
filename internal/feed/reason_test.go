package feed_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"adsb-explorer/internal/aircraft"
	"adsb-explorer/internal/decoder"
	"adsb-explorer/internal/feed"
)

type readFunc func() (aircraft.Frame, error)

func (f readFunc) Read(context.Context) (aircraft.Frame, error) { return f() }

func TestDecoderReasonReplacesReadError(t *testing.T) {
	now := time.Unix(1767268800, 0)
	var readErr error
	state, reason := decoder.StateStarting, ""
	f := feed.New(readFunc(func() (aircraft.Frame, error) { return aircraft.Frame{Now: now}, readErr }), feed.Options{
		Clock:         func() time.Time { return now },
		DecoderState:  func() decoder.State { return state },
		DecoderReason: func() string { return reason },
	})
	poll := func() feed.DecoderStatus {
		f.Poll(context.Background())
		return f.Snapshot().Decoder
	}

	readErr = errors.New("no file")
	if got := poll(); got.Error != "no file" {
		t.Errorf("without reason: %+v", got)
	}
	reason = "dongle not found"
	if got := poll(); got.Error != reason {
		t.Errorf("with reason: %+v", got)
	}
	state = decoder.StateStopped
	if got := poll(); got.Error != "" {
		t.Errorf("stopped: %+v", got)
	}
	state, readErr = decoder.StateRunning, nil
	if got := poll(); !got.OK || got.Error != "" {
		t.Errorf("good data: %+v", got)
	}
}
