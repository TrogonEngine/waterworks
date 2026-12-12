package sound

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	a "github.com/trogonengine/trogon/contracts/audio"
	"github.com/trogonengine/trogon/plugins/audio"
	"github.com/trogonengine/trogon/plugins/audio/null"
	"github.com/trogonengine/waterworks/game/autopilot"
)

// Observe commands accepted by the real route mixer. Replay one loop at
// a time to separate the pumps from each other and from footsteps.
type pumpStream struct {
	a.Output
	pumps    [3]a.Command
	listener a.Command
}

func (s *pumpStream) Submit(c a.Command) bool {
	if !s.Output.Submit(c) {
		return false
	}
	if c.Kind == a.Listener {
		s.listener = c
	}
	if (c.Kind == a.Play || c.Kind == a.Stop) && c.ID >= 1 && c.ID <= 3 {
		s.pumps[c.ID-1] = c
	}
	return true
}

type pumpMark [60]struct {
	head   a.Command
	camera mgl32.Vec3
}

func checkPumpMarks(t *testing.T, pilot autopilot.Pilot, s *pumpStream) {
	t.Helper()
	sim := pilot.Session
	for turn, yaw := range []float32{0, math.Pi} {
		if err := pilot.Face(yaw); err != nil {
			t.Fatal(err)
		}
		for i, x := range []float32{-9, -3, 0, 3, 9} {
			if err := pilot.Walk(x, -31.4, true, 500); err != nil {
				t.Fatal(err)
			}
			var mark pumpMark
			for j := range mark {
				if err := pilot.Wait(1); err != nil {
					t.Fatal(err)
				}
				pos := sim.Position()
				head := pos.Add(mgl32.Vec3{0, 1.6, 0})
				eye, rot := sim.Camera(pos, 0, 0)
				forward := rot.Rotate(mgl32.Vec3{0, 0, -1})
				angle, _ := sim.Angles()
				want := a.Pose{Position: head, Yaw: angle, Room: 2}
				onMark := math.Hypot(float64(pos[0]-x), float64(pos[2]+31.4)) <= .1
				facing := math.Abs(float64(forward[2])) >= .99 && (forward[2] > 0) == (turn == 1)
				if !onMark || !facing || !sim.Hall().Pumps || s.listener.Tick != sim.Tick() || s.listener.Sound.Pose != want {
					t.Fatalf("mark %.1f tick %d: listener %+v, want %+v, camera forward %v", x, sim.Tick(), s.listener.Sound.Pose, want, forward)
				}
				mark[j].head, mark[j].camera = s.listener, eye
			}
			pump := [5]int{0, 0, 1, 2, 2}[i]
			play := s.pumps[pump]
			sourceX := float32(pump-1) * 6
			want := a.Pose{Position: [3]float32{sourceX, -2.9, -34.4}, Room: 2}
			if play.Kind != a.Play || play.Sound.Clip == nil || !play.Sound.Spatial || play.Sound.Pose != want {
				t.Fatal("missing or misplaced pump", pump)
			}
			accept := func(l, r float64) bool {
				if x == sourceX {
					return l > 0 && math.Abs(r/l-1) < .05
				}
				if (x < sourceX) == (turn == 0) {
					return r > 2*l
				}
				return l > 2*r
			}
			l, r := mark.mix(t, play, "")
			t.Logf("x=%g yaw=%.2f pump %c 60 ticks L/R=%.3f", x, yaw, 'A'+pump, l/r)
			if !accept(l, r) {
				t.Fatal("wrong pump balance", l, r)
			}
			if i == 0 && turn == 0 {
				for _, mutation := range []string{"zero pan", "presentation camera"} {
					l, r := mark.mix(t, play, mutation)
					t.Logf("%s L/R=%.3f", mutation, l/r)
					if !(l > 0 && r > 0) || accept(l, r) {
						t.Fatal("expected audible mutant to fail the same balance check", mutation, l, r)
					}
				}
			}
		}
	}
}

func (m *pumpMark) mix(t *testing.T, play a.Command, mutation string) (float64, float64) {
	t.Helper()
	format := a.Format{Rate: 48000, Channels: 2}
	mixer := audio.New(format, 32)
	var device null.Device
	var l, r float64
	if err := device.Start(format, func(pcm []float32) {
		mixer.Render(pcm)
		for i := 0; i < len(pcm); i += 2 {
			l += float64(pcm[i] * pcm[i])
			r += float64(pcm[i+1] * pcm[i+1])
		}
	}); err != nil {
		t.Fatal(err)
	}
	defer device.Close()
	if !mixer.Submit(play) {
		t.Fatal("pump start dropped")
	}
	for _, frame := range m {
		c := frame.head
		switch mutation {
		case "zero pan":
			// No pan switch exists. Move the emitter onto the listener's
			// north axis at the same distance, making the pan term zero.
			p := mgl32.Vec3(c.Sound.Pose.Position)
			d := mgl32.Vec3(play.Sound.Pose.Position).Sub(p).Len()
			move := play
			move.Kind, move.Tick = a.Move, c.Tick
			move.Sound.Pose.Position = p.Add(mgl32.Vec3{0, 0, -d})
			if !mixer.Submit(move) {
				t.Fatal("move dropped")
			}
		case "presentation camera":
			c.Sound.Pose.Position = frame.camera
		}
		if !mixer.Submit(c) {
			t.Fatal("listener dropped")
		}
		device.Advance(format.Rate / 60)
	}
	if device.Frames != 48000 || mixer.Dropped() != 0 {
		t.Fatal(device.Frames, mixer.Dropped())
	}
	return math.Sqrt(l), math.Sqrt(r)
}
