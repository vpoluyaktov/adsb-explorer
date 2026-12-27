package server

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"time"

	"adsb-explorer/internal/auth"
	"adsb-explorer/internal/history"
)

// replaysAtOnce bounds the memory that parallel requests for tracks take.
const replaysAtOnce = 2

// Replayer reads recorded flights for replay; *history.Store implements it.
type Replayer interface {
	Replay(ctx context.Context, from, to time.Time) (history.Replay, error)
	Activity(ctx context.Context, from, to time.Time) (history.Activity, error)
	Days(ctx context.Context) (history.Days, error)
}

// span reads from and to, whole seconds, at most longest apart.
func span(r *http.Request, longest time.Duration) (from, to time.Time, ok bool) {
	values, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return from, to, false
	}
	from, ferr := time.Parse(time.RFC3339, values.Get("from"))
	to, terr := time.Parse(time.RFC3339, values.Get("to"))
	from, to = from.Truncate(time.Second), to.Truncate(time.Second)
	return from, to, ferr == nil && terr == nil && to.After(from) && to.Sub(from) <= longest
}

func (s *Server) handleReplay(w http.ResponseWriter, r *http.Request, _ string, _ auth.Session) {
	if s.opts.Replay == nil {
		s.writeError(w, http.StatusServiceUnavailable, "history unavailable")
		return
	}
	from, to, ok := span(r, history.ReplayMaxRange)
	if !ok {
		s.writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	compress := acceptsGzip(r)
	body, settled, err := s.replay(r.Context(), from, to, compress)
	if err != nil {
		if r.Context().Err() == nil {
			s.opts.Logger.Error("replay", "error", err)
		}
		s.writeError(w, http.StatusServiceUnavailable, "history unavailable")
		return
	}
	h := w.Header()
	h.Set("Content-Type", "application/json")
	h.Set("Vary", "Accept-Encoding")
	if compress {
		h.Set("Content-Encoding", "gzip")
	}
	h.Set("Cache-Control", "no-store")
	if settled {
		h.Set("Cache-Control", "private, max-age=3600")
	}
	if _, err := w.Write(body); err != nil {
		s.opts.Logger.Debug("write replay", "error", err)
	}
}

// replay builds the answer. Only the finished bytes stay while a slow browser
// reads them.
func (s *Server) replay(ctx context.Context, from, to time.Time, compress bool) (body []byte, settled bool, err error) {
	select {
	case s.replays <- struct{}{}:
		defer func() { <-s.replays }()
	case <-ctx.Done():
		return nil, false, ctx.Err()
	}
	replay, err := s.opts.Replay.Replay(ctx, from, to)
	if err != nil {
		return nil, false, err
	}
	answer := struct {
		history.Replay
		TimeZone string `json:"time_zone,omitempty"`
	}{replay, s.opts.ZoneName}
	var out bytes.Buffer
	if !compress {
		err = json.NewEncoder(&out).Encode(answer)
		return out.Bytes(), replay.Settled, err
	}
	// The fastest level: a Raspberry Pi serves this.
	z, err := gzip.NewWriterLevel(&out, gzip.BestSpeed)
	if err != nil {
		return nil, false, err
	}
	err = errors.Join(json.NewEncoder(z).Encode(answer), z.Close())
	return out.Bytes(), replay.Settled, err
}

func (s *Server) handleActivity(w http.ResponseWriter, r *http.Request, _ string, _ auth.Session) {
	if s.opts.Replay == nil {
		s.writeError(w, http.StatusServiceUnavailable, "history unavailable")
		return
	}
	from, to, ok := span(r, history.ActivityMaxRange)
	if !ok {
		s.writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	activity, err := s.opts.Replay.Activity(r.Context(), from, to)
	if err != nil {
		s.opts.Logger.Error("activity", "error", err)
		s.writeError(w, http.StatusServiceUnavailable, "history unavailable")
		return
	}
	s.writeJSON(w, http.StatusOK, struct {
		history.Activity
		TimeZone string `json:"time_zone,omitempty"`
	}{activity, s.opts.ZoneName})
}

func (s *Server) handleReplayDays(w http.ResponseWriter, r *http.Request, _ string, _ auth.Session) {
	if s.opts.Replay == nil {
		s.writeError(w, http.StatusServiceUnavailable, "history unavailable")
		return
	}
	days, err := s.opts.Replay.Days(r.Context())
	if err != nil {
		s.opts.Logger.Error("replay days", "error", err)
		s.writeError(w, http.StatusServiceUnavailable, "history unavailable")
		return
	}
	s.writeJSON(w, http.StatusOK, struct {
		history.Days
		TimeZone string `json:"time_zone,omitempty"`
	}{days, s.opts.ZoneName})
}
