package main

import (
	"testing"

	"adsb-explorer/internal/config"
)

func TestOnlineSourceChoice(t *testing.T) {
	cfg := config.Default()
	cfg.DataDir = t.TempDir()
	at := config.Location{Lat: 10, Lon: 20}
	source := func() string {
		s := newOnline(cfg, at)
		if s == nil {
			return "off"
		}
		defer s.Close()
		return s.Source()
	}
	if got := source(); got != "adsb.lol" {
		t.Errorf("without credentials: %s", got)
	}
	cfg.OpenSkyClientID, cfg.OpenSkyClientSecret = "id", "secret"
	if got := source(); got != "OpenSky" {
		t.Errorf("with credentials: %s", got)
	}
	at.Lon = 179.9
	if got := source(); got != "off" {
		t.Errorf("at the 180 degree meridian: %s", got)
	}
}
