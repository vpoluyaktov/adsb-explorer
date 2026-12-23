package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"

	"adsb-explorer/internal/auth"
	"adsb-explorer/internal/decoder"
)

// DecoderControl starts and stops the decoder; *decoder.Monitor implements it.
type DecoderControl interface {
	Start(ctx context.Context) (decoder.State, error)
	Stop(ctx context.Context) (decoder.State, error)
}

type decoderResponse struct {
	State decoder.State `json:"state"`
}

func (s *Server) handleDecoder(w http.ResponseWriter, r *http.Request, _ string, sess auth.Session) {
	if sess.Role != auth.RoleAdmin {
		s.writeError(w, http.StatusForbidden, "forbidden")
		return
	}
	var req struct {
		Action string `json:"action"`
	}
	if !decodeJSON(w, r, &req) || (req.Action != "start" && req.Action != "stop") {
		s.writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	if s.opts.Decoder == nil {
		s.opts.Logger.Error("decoder control is not configured")
		s.writeError(w, http.StatusBadGateway, "decoder control failed")
		return
	}

	action := s.opts.Decoder.Start
	if req.Action == "stop" {
		action = s.opts.Decoder.Stop
	}
	s.opts.Logger.Info("decoder action", "action", req.Action, "user", sess.Username)
	state, err := action(r.Context())
	if err != nil {
		s.opts.Logger.Error("decoder action failed", "action", req.Action, "user", sess.Username, "error", err)
		s.writeError(w, http.StatusBadGateway, "decoder control failed")
		return
	}
	s.writeJSON(w, http.StatusOK, decoderResponse{State: state})
}

// decodeJSON reads a small request body holding exactly one JSON value.
func decodeJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		return false
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRequestBody))
	if err := dec.Decode(v); err != nil {
		return false
	}
	_, err = dec.Token()
	return errors.Is(err, io.EOF)
}
