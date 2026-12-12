package session_test

import (
	"math"
	"math/rand/v2"
	"os"
	"testing"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/waterworks/game/autopilot"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
)

func TestDropAnywhere(t *testing.T) {
	t.Run("refgame.drop-anywhere", func(t *testing.T) {
		s := start(t, settings.Defaults("en"))
		pilot := autopilot.Pilot{Session: s, Step: s.Step}
		check := func(err error) {
			t.Helper()
			if err != nil {
				t.Fatal(err)
			}
		}
		f, err := os.Open("../../testdata/scenarios/refgame/slice.json")
		check(err)
		defer f.Close()
		sc, err := autopilot.Parse(f)
		check(err)
		for i, step := range sc.Steps {
			if step.Assert == "carrying" {
				sc.Steps = sc.Steps[:i+1]
				break
			}
		}
		check(pilot.Run(sc, false))
		for _, p := range [][2]float32{{-1.2, -20.9}, {.56, -21}, {.56, -26}, {0, -27}} {
			check(pilot.Walk(p[0], p[1], true, 300))
		}
		cp, err := s.Checkpoint()
		check(err)
		seeds := 1000
		if testing.Short() {
			seeds = 12
		}
		fallback := 0
		for seed := range seeds {
			check(s.Restore(cp))
			rng := rand.New(rand.NewPCG(uint64(seed), 42))
			check(pilot.Walk(18*rng.Float32()-9, -25.15-4*rng.Float32(), true, 220))
			yaw := rng.Float32() * 2 * math.Pi
			check(pilot.Face(yaw))
			check(s.Step(session.Frame{Tick: s.Tick() + 1, Command: session.Drop}))
			pos := s.Hall().Dropped
			if s.Target() != session.Fuse || s.Hall().Carrying || pos == (mgl32.Vec3{}) {
				t.Fatalf("seed %d: drop failed from %v hand %v yaw %v", seed, s.Position(), s.Hand(), yaw)
			}
			if math.Abs(float64(pos[1]+4.34)) > .002 {
				t.Fatalf("seed %d: off floor %v", seed, pos)
			}
			if math.Abs(float64(pos[0]-s.Position()[0])-.8*math.Sin(float64(yaw))) > .01 {
				fallback++
			}
			for _, b := range s.Blocks() {
				half := b.Size.Mul(.5)
				switch {
				case b.IsGalleryGate():
					b.Center[2] -= 1.05
					half[2] += 1.05
				case b.Seal() >= 0:
					b.Center[2] -= .75
					half[2] += .75
				case b.IsDoor():
					b.Center[0] += 1.05
					half[0] += 1.05
				case b.IsNorthGate():
					b.Center[1] += 1.5
					half[1] += 1.5
				}
				d := b.Rotation.Conjugate().Rotate(pos.Sub(b.Center))
				if math.Abs(float64(d[0])) < float64(half[0]+.095) && math.Abs(float64(d[1])) < float64(half[1]+.159) && math.Abs(float64(d[2])) < float64(half[2]+.095) {
					t.Fatalf("seed %d: overlaps %s at %v", seed, b.Name, pos)
				}
			}
			check(pilot.Interact())
			if !s.Hall().Carrying || s.Hall().Dropped != (mgl32.Vec3{}) {
				t.Fatal("pickup", seed)
			}
		}
		t.Logf("%d drops and pickups, %d fallback placements", seeds, fallback)
	})
}

func TestCarriedEntityChangesScope(t *testing.T) {
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	f, err := os.Open("../../testdata/scenarios/refgame/slice.json")
	check(err)
	defer f.Close()
	sc, err := autopilot.Parse(f)
	check(err)
	s, err := session.NewStreaming(sc.Seed, settings.Defaults("en"))
	check(err)
	defer s.Close()
	origin := s.Hall().FuseRoom
	if origin == (uuid.UUID{}) || s.FuseResident() {
		t.Fatal("expected absent fuse", origin)
	}
	for i, step := range sc.Steps {
		if step.Assert == "carrying" {
			sc.Steps = sc.Steps[:i+1]
			break
		}
	}
	pilot := autopilot.Offline(s, s.Step)
	check(pilot.Run(sc, false))
	for _, p := range [][2]float32{{-1.2, -20.9}, {.56, -21}, {.56, -26}, {0, -27}} {
		check(pilot.Walk(p[0], p[1], true, 300))
	}
	if !s.SluiceActive() || !s.Hall().Carrying || s.Hall().FuseRoom != (uuid.UUID{}) {
		t.Fatal("pickup did not transfer to level")
	}
	check(s.ForceUnloadSluiceForTest())
	if s.SluiceActive() || !s.FuseResident() || !s.Hall().Carrying {
		t.Fatal("lost fuse with origin room")
	}
	check(s.Step(session.Frame{Tick: s.Tick() + 1, Command: session.Drop}))
	dropped := s.Hall()
	if !s.FuseResident() || dropped.FuseRoom != uuid.MustParse("12eaf527-2ee2-5c2b-9288-764cb7797f9a") || s.Target() != session.Fuse {
		t.Fatal("wrong floor", dropped)
	}
	cp, err := s.Checkpoint()
	check(err)
	hash := s.Hash()
	check(s.Step(session.Frame{Tick: s.Tick() + 1, Interact: true}))
	if !s.Hall().Carrying || s.Hall().FuseRoom != (uuid.UUID{}) {
		t.Fatal("second pickup")
	}
	check(s.Restore(cp))
	if s.Hash() != hash || s.Hall().FuseRoom != dropped.FuseRoom || s.Target() != session.Fuse {
		t.Fatal("restored ownership")
	}
}
