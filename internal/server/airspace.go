package server

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"strings"

	"adsb-explorer/internal/airspace"
	"adsb-explorer/internal/auth"
)

// AirspaceProvider supplies the map; *airspace.Service implements it.
type AirspaceProvider interface {
	Response() airspace.Response
}

func (s *Server) handleAirspace(w http.ResponseWriter, r *http.Request, _ string, _ auth.Session) {
	var m airspace.Response
	if s.opts.Airspace != nil {
		m = s.opts.Airspace.Response()
	}
	// Browsers may keep the map, but must ask whether it is still current.
	w.Header().Set("Cache-Control", "private, no-cache")
	if m.Gzip == nil {
		s.writeJSON(w, http.StatusOK, map[string]bool{"available": false})
		return
	}
	w.Header().Set("ETag", m.ETag)
	w.Header().Set("Vary", "Accept-Encoding")
	for _, tag := range strings.Split(r.Header.Get("If-None-Match"), ",") {
		if strings.TrimPrefix(strings.TrimSpace(tag), "W/") == strings.TrimPrefix(m.ETag, "W/") {
			w.WriteHeader(http.StatusNotModified)
			return
		}
	}
	var body io.Reader = bytes.NewReader(m.Gzip)
	if acceptsGzip(r) {
		w.Header().Set("Content-Encoding", "gzip")
	} else {
		z, err := gzip.NewReader(body)
		if err != nil {
			s.opts.Logger.Error("decompress map", "error", err)
			s.writeError(w, http.StatusInternalServerError, "internal error")
			return
		}
		body = z
	}
	w.Header().Set("Content-Type", "application/json")
	if _, err := io.Copy(w, body); err != nil {
		s.opts.Logger.Debug("write map", "error", err)
	}
}

func acceptsGzip(r *http.Request) bool {
	for _, part := range strings.Split(r.Header.Get("Accept-Encoding"), ",") {
		name, params, _ := strings.Cut(strings.TrimSpace(part), ";")
		if strings.EqualFold(name, "gzip") {
			return strings.ReplaceAll(params, " ", "") != "q=0"
		}
	}
	return false
}
