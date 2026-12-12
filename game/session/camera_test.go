package session_test

import (
	"math"
	"os"
	"testing"

	"github.com/trogonengine/waterworks/game/autopilot"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
)

func TestFollowCameraClearance(t *testing.T) {
	s := start(t, settings.Defaults("en"))
	f, err := os.Open("../../testdata/scenarios/refgame/slice.json")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc, err := autopilot.Parse(f)
	if err != nil {
		t.Fatal(err)
	}
	blocks, err := session.LevelBlocks()
	if err != nil {
		t.Fatal(err)
	}
	var ticks [2]int
	pilot := autopilot.Pilot{Session: s, Step: func(frame session.Frame) error {
		if err := s.Step(frame); err != nil {
			return err
		}
		pos := s.Position()
		if pos[2] > -4.4 {
			return nil
		}
		if pos[2] < -24.4 {
			ticks[1]++
		} else {
			ticks[0]++
		}
		for _, yaw := range []float32{0, math.Pi / 2, math.Pi, -math.Pi / 2} {
			eye, _ := s.Camera(pos, yaw, 0)
			for _, b := range blocks {
				if b.IsDoor() {
					b.Center = s.DoorPosition()
				}
				local := b.Rotation.Conjugate().Rotate(eye.Sub(b.Center))
				d2 := float64(0)
				for i, x := range local {
					d := max(0, math.Abs(float64(x))-float64(b.Size[i])*.5)
					d2 += d * d
				}
				if d2 < .04 {
					t.Fatalf("tick %d eye %v yaw %f clearance %f from %s", frame.Tick, eye, yaw, math.Sqrt(d2), b.Name)
				}
			}
		}
		return nil
	}}
	if err := pilot.Run(sc, false); err != nil {
		t.Fatal(err)
	}
	if min(ticks[0], ticks[1]) == 0 {
		t.Fatal("missing path")
	}
	t.Log("ticks by room", ticks)
}
