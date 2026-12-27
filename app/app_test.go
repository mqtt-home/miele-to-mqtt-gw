package main

import (
	"strings"
	"testing"
	"time"

	"github.com/mqtt-home/miele-to-mqtt-gw/config"
)

func TestLoginWarning(t *testing.T) {
	cfg := config.MieleConfig{ReloginWarningDays: 14}
	now := time.Date(2026, 12, 27, 8, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		name      string
		required  bool
		expiresAt time.Time
		want      string
	}{
		{"unknown expiry", false, time.Time{}, ""},
		{"far away", false, now.AddDate(0, 0, 15), ""},
		{"soon", false, now.AddDate(0, 0, 3), "expires on 2026-12-30"},
		{"login required", true, now.AddDate(0, 0, -1), "required"},
	} {
		got := loginWarning(cfg, c.required, c.expiresAt, now)
		if (c.want == "") != (got == "") || !strings.Contains(got, c.want) {
			t.Errorf("%s: %q", c.name, got)
		}
	}
}
