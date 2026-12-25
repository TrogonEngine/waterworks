package sound

import (
	"math"
	"os"
	"testing"

	a "github.com/trogonengine/trogon/core/contracts/audio"
	audio "github.com/trogonengine/trogon/mixer"
	"github.com/trogonengine/waterworks/game/autopilot"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
)

func TestRoom3Audio(t *testing.T) {
	t.Run("refgame.r3.audio", func(t *testing.T) {
		p := settings.Defaults("en")
		sim, err := session.New(42, p)
		if err != nil {
			t.Fatal(err)
		}
		defer sim.Close()
		f, err := os.Open("../../testdata/scenarios/refgame/slice.json")
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		sc, err := autopilot.Parse(f)
		if err != nil {
			t.Fatal(err)
		}
		format := a.Format{Rate: 48000, Channels: 2}
		mixer := audio.New(format, 32)
		stream := &pumpStream{Output: mixer}
		s := New(stream)
		var frame [1600]float32
		pilot := autopilot.Pilot{Session: sim, Step: func(f session.Frame) error {
			if err := sim.Step(f); err != nil {
				return err
			}
			s.Update(sim, p)
			mixer.Render(frame[:])
			return nil
		}}
		if err := pilot.Run(sc, false); err != nil {
			t.Fatal(err)
		}
		if s.active != [3]bool{true, true, true} || mixer.Dropped() != 0 {
			t.Fatal("missing pump", s.active)
		}
		// Solo one loop at a time to measure its contribution.
		measure := func(i int, pose a.Pose) (float64, float64) {
			m := audio.New(format, 32)
			m.Submit(a.Command{Kind: a.Listener, Sound: a.Sound{Pose: pose}})
			m.Submit(a.Command{Kind: a.Play, Sound: s.pumpSound(i)})
			m.Render(frame[:])
			b := make([]float32, 96000)
			m.Render(b)
			var l, r float64
			for j := 0; j < len(b); j += 2 {
				l += float64(b[j] * b[j])
				r += float64(b[j+1] * b[j+1])
			}
			return math.Sqrt(l), math.Sqrt(r)
		}
		for _, x := range []float32{-9, -3} {
			if err := pilot.Walk(x, -31.4, true, 500); err != nil {
				t.Fatal(err)
			}
			for _, yaw := range []float32{0, math.Pi} {
				if err := pilot.Face(yaw); err != nil {
					t.Fatal(err)
				}
				pose := Listener(sim)
				if pose.Room != 2 || pose.Position[1] != sim.Position()[1]+1.6 {
					t.Fatal(pose)
				}
				l, r := measure(0, pose)
				t.Logf("x %.2f yaw %.2f L/R %.2f", pose.Position[0], yaw, l/r)
				if (x < -6) == (yaw == 0) {
					if !(r > 2*l) {
						t.Fatal(l, r)
					}
				} else if !(l > 2*r) {
					t.Fatal(l, r)
				}
			}
		}
		// Isolate distance from pan and portal attenuation at exact
		// reference distances, separately from the walked marks below.
		for _, yaw := range []float32{0, math.Pi} {
			pose := Listener(sim)
			pose.Yaw = yaw
			pose.Position = [3]float32{0, -2.9, -32.4}
			near, _ := measure(1, pose)
			pose.Position[2] = -14.4
			far, _ := measure(1, pose)
			db := 20 * math.Log10(near/far)
			t.Logf("pump B 2m to 20m %.2f dB yaw %.2f", db, yaw)
			if !(far > 0 && db >= 20) {
				t.Fatal(near, far)
			}
		}
		checkPumpMarks(t, pilot, stream)
		if mixer.Dropped() != 0 {
			t.Fatal("dropped route commands")
		}
	})
}

func TestMuffledHub(t *testing.T) {
	t.Run("refgame.r5.audio", func(t *testing.T) {
		p := settings.Defaults("en")
		sim, err := session.New(42, p)
		if err != nil {
			t.Fatal(err)
		}
		defer sim.Close()
		f, err := os.Open("../../testdata/scenarios/refgame/store.json")
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		sc, err := autopilot.Parse(f)
		if err != nil {
			t.Fatal(err)
		}
		m := audio.New(a.Format{Rate: 48000, Channels: 2}, 32)
		scene := New(m)
		var frames [1600]float32
		measured, vestibule := false, false
		pilot := autopilot.Pilot{Session: sim, Step: func(f session.Frame) error {
			if err := sim.Step(f); err != nil {
				return err
			}
			scene.Update(sim, p)
			m.Render(frames[:])
			if !vestibule && Listener(sim).Room == 4 && sim.Hall().Store.Doors == [2]int{} {
				// Solo B without changing its position or the actual portal graph.
				for _, id := range []uint32{1, 3, 4, 6, 7, trickleID, dripID} {
					m.Submit(a.Command{Kind: a.Stop, ID: id})
				}
				measure := func() (float64, float64) {
					// Discard fades, then project one second onto the pump's
					// 2700 Hz harmonic (the only partial above 2 kHz).
					b := make([]float32, 96000)
					m.Render(frames[:])
					m.Render(b)
					var total, re, im float64
					for j := 0; j < len(b); j += 2 {
						x := float64(b[j]) + float64(b[j+1])
						sn, cs := math.Sincos(2 * math.Pi * 2700 * float64(j/2) / 48000)
						total += x * x
						re += x * cs
						im += x * sn
					}
					return math.Sqrt(total), math.Hypot(re, im)
				}
				shut, hiShut := measure()
				m.Submit(a.Command{Kind: a.Door, From: 2, To: 4})
				open, hiOpen := measure()
				db, high := 20*math.Log10(open/shut), 20*math.Log10(hiOpen/hiShut)
				t.Logf("vestibule pump B attenuation %.2f dB, 2700 Hz %.2f dB", db, high)
				if !(shut > 0 && hiShut > 0 && db >= 12 && high >= 12) || m.Dropped() != 0 {
					t.Fatal("insufficient occlusion")
				}
				// Restore the scene mix before measuring both seals from inside the store.
				m.Submit(a.Command{Kind: a.Door, From: 2, To: 4, Closed: true})
				for _, i := range []int{0, 2} {
					m.Submit(a.Command{Kind: a.Play, ID: uint32(i + 1), Sound: scene.pumpSound(i)})
				}
				vestibule = true
			}
			if !measured && Listener(sim).Room == 5 && sim.Position()[0] > 18.6 && sim.Hall().Store.Doors == [2]int{} {
				// Same position and pump loops, with both portals bypassed only
				// for the reference mix. Never change the simulation's doors.
				// Stop the seal's click and the footsteps: only pumps count.
				for id := uint32(4); id <= 7; id++ {
					m.Submit(a.Command{Kind: a.Stop, ID: id})
				}
				b := make([]float32, 96000)
				energy := func() float64 {
					m.Render(frames[:])
					m.Render(b)
					var sum float64
					for _, v := range b {
						sum += float64(v * v)
					}
					return math.Sqrt(sum / float64(len(b)))
				}
				shut := energy()
				m.Submit(a.Command{Kind: a.Door, From: 2, To: 4})
				m.Submit(a.Command{Kind: a.Door, From: 4, To: 5})
				open := energy()
				if !(shut > 0 && open > shut*15.84) {
					t.Fatal("expected 24 dB", open, shut)
				}
				t.Logf("two doors %.2f dB", 20*math.Log10(shut/open))
				measured = true
			}
			return nil
		}}
		if err := pilot.Run(sc, false); err != nil {
			t.Fatal(err)
		}
		if !measured || !vestibule {
			t.Fatal("missing store sample")
		}
	})
}
