package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/waterworks/game/autopilot"
)

// Use the same entry and sluice waypoints as the window bench. Later
// rooms have their own scenarios and capture routes.
func TestRunsAtBaselineLimits(t *testing.T) {
	if !slices.Contains(goldenBackends(t), gfx.BackendVulkan) {
		t.Skip("run with GOD3_GOLDEN_BACKENDS=vulkan")
	}
	f, err := os.Open("../../testdata/scenarios/refgame/slice.json")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc, err := autopilot.Parse(f)
	if err != nil {
		t.Fatal(err)
	}
	sc.Mutation = nil
	sc.Capture = true
	capture := func(name string, steps []autopilot.Step) string {
		sc.Steps = steps
		data, err := json.Marshal(sc)
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(t.TempDir(), name+".json")
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	end := slices.IndexFunc(sc.Steps, func(s autopilot.Step) bool { return s.Assert == "open" })
	if end < 0 {
		t.Fatal("missing sluice waypoint")
	}
	sluice := append(slices.Clone(sc.Steps[:end+1]), autopilot.Step{Walk: &[2]float32{0, -5.5}}, autopilot.Step{Walk: &[2]float32{-1.2, -6.3}}, autopilot.Step{Walk: &[2]float32{-1.2, -13}})
	routes := []string{capture("entry", []autopilot.Step{{Wait: 1}}), capture("sluice", sluice), "../../testdata/captures/steam.json", "../../testdata/scenarios/refgame/gallery.json", "../../testdata/captures/aisle6.json", "../../testdata/captures/lectern.json"}
	for i, name := range []string{"entry", "sluice", "pumps", "gallery", "store", "maps"} {
		t.Run(name, func(t *testing.T) {
			r := renderGolden(t, gfx.BackendVulkan, goldenCase{route: routes[i], width: 320, height: 180, frames: 1})
			if r.Caps.Limits != gfx.BaselineLimits() {
				t.Fatalf("device not at baseline: %+v", r.Caps)
			}
			if r.MeanInstances == 0 || r.MeanDraws == 0 || hasMagenta(r.Image) {
				t.Fatal("missing draws or error material")
			}
		})
	}
}
