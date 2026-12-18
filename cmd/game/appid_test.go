package main

import (
	"log/slog"
	"strings"
	"testing"

	"github.com/trogonengine/waterworks/game/settings"
)

// TestWaylandAppID: the game window carries the application ID, which is
// reverse-DNS as desktop entries need, and the same ID names the game's
// XDG directories; the release archive names its desktop entry and icon
// after it (cmd/release).
func TestWaylandAppID(t *testing.T) {
	wc := windowConfig("The Waterworks", true, slog.New(slog.DiscardHandler))
	if wc.AppID != settings.AppID {
		t.Fatalf("window app ID %q, want %q", wc.AppID, settings.AppID)
	}
	// The launcher matches the window even when the title is translated.
	localized := windowConfig("As Águas", false, slog.New(slog.DiscardHandler))
	if localized.AppID != wc.AppID {
		t.Fatalf("localized window app ID %q, want %q", localized.AppID, wc.AppID)
	}
	parts := strings.Split(wc.AppID, ".")
	if len(parts) < 3 {
		t.Fatalf("app ID %q is not reverse-DNS", wc.AppID)
	}
	for _, p := range parts {
		if p == "" || p[0] >= '0' && p[0] <= '9' || strings.Trim(p, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_-") != "" {
			t.Fatalf("app ID %q has a bad element %q", wc.AppID, p)
		}
	}
}
