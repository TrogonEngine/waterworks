package main

import (
	"encoding/json"
	"image"
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/headless"
	"github.com/trogonengine/waterworks/game/autopilot"
)

func TestGoldenGallerySwitches(t *testing.T) {
	if !slices.Contains(goldenBackends(t), gfx.BackendVulkan) {
		t.Skip("enable GOD3_GOLDEN_BACKENDS=vulkan for gallery captures")
	}
	f, err := os.Open("../../testdata/scenarios/refgame/gallery.json")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc, err := autopilot.Parse(f)
	if err != nil {
		t.Fatal(err)
	}
	route := filepath.Join(t.TempDir(), "gallery.json")
	capture := func(steps []autopilot.Step, yaw float32) *headless.Result {
		part := sc
		// A camera probe stops before the full scenario’s final assertion.
		part.Capture, part.Mutation = true, nil
		part.Steps = append(slices.Clone(steps), autopilot.Step{Wait: 165}, autopilot.Step{Face: &yaw})
		data, err := json.Marshal(part)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(route, data, 0600); err != nil {
			t.Fatal(err)
		}
		return renderGolden(t, gfx.BackendVulkan, goldenCase{route: route, width: 320, height: 180})
	}
	// Use the real route up to each bank of switch interactions. The
	// chase has eight columns, advancing once per 20 simulation ticks.
	start := slices.IndexFunc(sc.Steps, func(s autopilot.Step) bool { return s.Assert == "pumps" })
	if start < 0 {
		t.Fatal("no pump checkpoint")
	}
	for board, turns := range []int{1, 3, 2, 1} {
		for start < len(sc.Steps) && !sc.Steps[start].Interact {
			start++
		}
		if start == len(sc.Steps) {
			t.Fatal("missing switch", board)
		}
		yaw := -float32(board) * math.Pi / 2
		before := capture(sc.Steps[:start], yaw)
		for turns > 0 && start < len(sc.Steps) {
			if sc.Steps[start].Interact {
				turns--
			}
			start++
		}
		after := capture(sc.Steps[:start], yaw)
		checkBoard(t, board, before.Image, after.Image)
	}
	// Return along the east wall and look west through the doorway.
	door := append(slices.Clone(sc.Steps), autopilot.Step{Walk: &[2]float32{-14, -30}}, autopilot.Step{Walk: &[2]float32{-11, -30}})
	lights := capture(door, -math.Pi/2).Stats.Lights
	t.Logf("doorway %+v", lights)
	if lights.Lights < 192 || lights.Lights > 256 || lights.Overflow != 0 || lights.ClusterOverflow != 0 {
		t.Fatal(lights)
	}
}

func checkBoard(t *testing.T, board int, before, after *image.NRGBA) {
	t.Helper()
	spacing := 24.7
	if board == 2 {
		spacing = 23.7
	} // south switch is slightly farther from the camera
	for row := range 6 {
		for col := range 8 {
			if row >= 3 && (col == 3 || col == 4) {
				continue
			} // Keeper occludes the lower centre
			x, y := int(160+(float64(col)-3.5)*spacing), 50+row*10
			a, b := before.NRGBAAt(x, y), after.NRGBAAt(x, y)
			// Off, a lamp is grey in the light of the room's lamps, at most
			// 200 on board 2. On, it is bright and yellow.
			if a.R > 210 || int(a.R)-int(a.B) > 25 || b.R < 240 || b.G < 190 || int(b.R)-int(b.B) < 40 || int(b.R)-int(a.R) < 45 {
				t.Fatalf("board %d lamp (%d,%d) at (%d,%d): %v -> %v", board, row, col, x, y, a, b)
			}
		}
	}
}
