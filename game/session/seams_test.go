package session_test

import (
	"bytes"
	"math"
	"os"
	"testing"

	"github.com/trogonengine/waterworks/game/autopilot"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
)

// TestRoomSeams approaches through the ordinary door triggers and crosses
// both ways. Measure progress along the crossing axis so lateral sliding
// cannot hide a stall. Endpoints straddle each authored floor boundary.
func TestRoomSeams(t *testing.T) {
	data, err := os.ReadFile("../../testdata/scenarios/refgame/slice.json")
	if err != nil {
		t.Fatal(err)
	}
	sc, err := autopilot.Parse(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	type point = [2]float32
	for _, tc := range []struct {
		name  string
		floor float32
		via   []point
		a, b  point
	}{
		{"entry", 0, nil, point{0, -3.25}, point{0, -4.75}},
		{"pumps", -4.5, []point{{0, -26}}, point{.56, -25.15}, point{.56, -23.65}},
		{"maps", -1.5, []point{{-14, -30}, {-10.6, -30}}, point{-10.6, -43.65}, point{-10.6, -45.15}},
		{"lock", -4.5, []point{{0, -27.05}}, point{11.25, -27.05}, point{12.75, -27.05}},
		{"store", -4.5, []point{{0, -27.05}}, point{15.45, -27.05}, point{16.95, -27.05}},
		{"gallery", -4.5, []point{{0, -30}}, point{-11.25, -30}, point{-12.75, -30}},
		{"depot", -4.5, nil, point{6, -43.65}, point{6, -45.15}},
		// The entry hall's open south side onto the yard's ground mesh.
		{"yard", 0, nil, point{0, 3.25}, point{0, 4.75}},
	} {
		t.Run("refgame.seams/"+tc.name, func(t *testing.T) {
			s := start(t, settings.Defaults("en"))
			p := autopilot.Pilot{Session: s, Step: s.Step}
			route := sc
			if tc.name == "maps" {
				data, err := os.ReadFile("../../testdata/scenarios/refgame/gallery.json")
				if err != nil {
					t.Fatal(err)
				}
				route, err = autopilot.Parse(bytes.NewReader(data))
				if err != nil {
					t.Fatal(err)
				}
			}
			if tc.name == "depot" {
				data, err := os.ReadFile("../../testdata/scenarios/refgame/maps.json")
				if err != nil {
					t.Fatal(err)
				}
				route, err = autopilot.Parse(bytes.NewReader(data))
				if err != nil {
					t.Fatal(err)
				}
				// Solve the valve sequence, stopping before the final walk through the gate.
				route.Steps = route.Steps[:len(route.Steps)-2]
			}
			if tc.name == "entry" || tc.name == "yard" {
				for i, step := range route.Steps {
					if step.Assert == "open" {
						route.Steps = route.Steps[:i+1]
						break
					}
				}
			}
			if err := p.Run(route, false); err != nil {
				t.Fatal(err)
			}
			for _, v := range append(tc.via, tc.a) {
				if err := p.Walk(v[0], v[1], true, 600); err != nil {
					t.Fatal(err)
				}
			}
			if err := p.Wait(60); err != nil {
				t.Fatal(err)
			}
			axis := 0
			if tc.a[0] == tc.b[0] {
				axis = 2
			}
			for _, run := range []bool{false, true} {
				speed := 1.6
				if run {
					speed = 4.5
				}
				slow, worst := 0, 0
				minSpeed := math.Inf(1)
				for i := range 100 {
					dst := tc.b
					if i%2 != 0 {
						dst = tc.a
					}
					direction := math.Copysign(1, float64(dst[axis/2]-s.Position()[axis]))
					p.Step = func(f session.Frame) error {
						prev := s.Position()
						if err := s.Step(f); err != nil {
							return err
						}
						pos := s.Position()
						actual := float64(pos[axis]-prev[axis]) * 60 * direction
						minSpeed = min(minSpeed, actual)
						if actual < speed*.5 {
							slow++
						} else {
							slow = 0
						}
						worst = max(worst, slow)
						if slow > 2 || pos[1] < tc.floor-.0001 || !s.OnFloor() {
							t.Fatalf("run=%t crossing %d tick %d pos %v speed %.3f grounded %t", run, i, s.Tick(), pos, actual, s.OnFloor())
						}
						return nil
					}
					if err := p.Walk(dst[0], dst[1], run, 90); err != nil {
						t.Fatal(err)
					}
				}
				t.Logf("100 crossings at %.1f m/s, minimum %.4f, longest slow streak %d", speed, minSpeed, worst)
			}
		})
	}
}
