//go:build dev

package main

import "testing"

func TestCampaignScriptIsolation(t *testing.T) {
	for _, d := range []development{{bench: benchRun{room: "refgame.slice"}}, {record: "one"}, {replay: "two"}, {scenario: "three"}, {preview: "four"}, {demo: true}, {measureUI: true}} {
		if d.campaignEnabled() {
			t.Fatal("scripted run uses profile")
		}
	}
	if !new(development).campaignEnabled() {
		t.Fatal("normal play disabled")
	}
}
