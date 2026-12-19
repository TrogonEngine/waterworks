package session_test

import (
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"strconv"
	"testing"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/waterworks/game/autopilot"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
)

// Seed 38 rejects the requested spot but still permits a safe pickup.
const blockedSeed = 38

type dropResult struct {
	session.DropTrace
	Tick                 uint64
	Position             mgl32.Vec3
	Room                 uuid.UUID
	DropHash, PickupHash uint64
}

type dropTrial struct {
	pilot      autopilot.Pilot
	checkpoint session.Checkpoint
}

// Start in a fresh session and save the pump hall checkpoint once.
func newDropTrial(t *testing.T) dropTrial {
	t.Helper()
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

	return dropTrial{pilot, cp}
}

func (trial dropTrial) prepare(t *testing.T, seed uint64) {
	t.Helper()
	pilot := trial.pilot
	s := pilot.Session
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("seed %d tick %d: %v", seed, s.Tick(), err)
		}
	}
	check(s.Restore(trial.checkpoint))
	rng := rand.New(rand.NewPCG(seed, 42))
	check(pilot.Walk(18*rng.Float32()-9, -25.15-4*rng.Float32(), true, 220))
	check(pilot.Face(rng.Float32() * 2 * math.Pi))
}

func (trial dropTrial) run(t *testing.T, seed uint64) dropResult {
	t.Helper()
	trial.prepare(t, seed)
	s := trial.pilot.Session
	trace, err := s.StepDrop()
	if err != nil {
		t.Fatalf("seed %d tick %d: %v", seed, s.Tick(), err)
	}
	pos := s.Hall().Dropped
	result := dropResult{DropTrace: trace, Tick: s.Tick(), Position: pos, Room: s.Hall().FuseRoom, DropHash: s.Hash()}
	if s.Target() != session.Fuse || s.Hall().Carrying || pos == (mgl32.Vec3{}) {
		t.Fatalf("seed %d: drop failed from %v hand %v: %+v", seed, s.Position(), s.Hand(), result)
	}
	if math.Abs(float64(pos[1]+4.34)) > .002 {
		t.Fatalf("seed %d: off floor: %+v", seed, result)
	}
	if trace.Fallback {
		if trace.FailureTick != result.Tick {
			t.Fatalf("seed %d: wrong failure tick: %+v", seed, result)
		}
	} else if trace.FailureTick != 0 || trace.ContactStage != "support" {
		t.Fatalf("seed %d: expected direct support: %+v", seed, result)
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
			t.Fatalf("seed %d: overlaps %s: %+v", seed, b.Name, result)
		}
	}

	if err := trial.pilot.Interact(); err != nil {
		t.Fatalf("seed %d: pickup: %v: %+v", seed, err, result)
	}
	if !s.Hall().Carrying || s.Hall().Dropped != (mgl32.Vec3{}) {
		t.Fatalf("seed %d: pickup failed: %+v", seed, result)
	}
	result.PickupHash = s.Hash()
	return result
}

func TestDropTracePreservesReplay(t *testing.T) {
	trial := newDropTrial(t)
	s := trial.pilot.Session
	for _, seed := range []uint64{0, blockedSeed, 271} {
		got := trial.run(t, seed)
		trial.prepare(t, seed)
		if err := s.Step(session.Frame{Tick: s.Tick() + 1, Command: session.Drop}); err != nil {
			t.Fatal(err)
		}
		if got.DropHash != s.Hash() {
			t.Fatalf("seed %d: tracing changed drop state", seed)
		}
		if err := trial.pilot.Interact(); err != nil {
			t.Fatal(err)
		}
		if got.PickupHash != s.Hash() {
			t.Fatalf("seed %d: tracing changed pickup state", seed)
		}
	}
}

func TestReplayDropSeed(t *testing.T) {
	seed := uint64(blockedSeed)
	if raw, ok := os.LookupEnv("WATERWORKS_DROP_SEED"); ok {
		var err error
		if seed, err = strconv.ParseUint(raw, 10, 64); err != nil {
			t.Fatal("WATERWORKS_DROP_SEED:", err)
		}
	}
	t.Logf("seed %d: %+v", seed, newDropTrial(t).run(t, seed))
}

func TestDropAnywhere(t *testing.T) {
	t.Run("refgame.drop-anywhere", func(t *testing.T) {
		trial := newDropTrial(t)
		seeds := 1000
		if testing.Short() {
			seeds = 12
		}
		fallback := 0
		for seed := range seeds {
			got := trial.run(t, uint64(seed))
			if got.Fallback {
				fallback++
				t.Logf("seed %d: %+v", seed, got)
			}
			if seed == blockedSeed || got.Fallback {
				checkDropReplay(t, uint64(seed), got)
			}
		}
		t.Logf("%d drops and pickups, %d fallback placements", seeds, fallback)
		if seeds <= blockedSeed {
			checkDropReplay(t, blockedSeed, trial.run(t, blockedSeed))
		}
	})
}

func checkDropReplay(t *testing.T, seed uint64, sweep dropResult) {
	t.Helper()
	t.Run(fmt.Sprintf("isolated-%d", seed), func(t *testing.T) {
		if seed == blockedSeed && (!sweep.Fallback || sweep.ContactStage != "sweep" ||
			sweep.FirstContact.Entity != uuid.MustParse("27ceab8c-8baf-5807-82f1-26d5d82d1e25")) {
			t.Fatalf("seed %d lost its obstruction: %+v", seed, sweep)
		}
		if isolated := newDropTrial(t).run(t, seed); isolated != sweep {
			t.Fatalf("seed %d differs: isolated %+v, sweep %+v", seed, isolated, sweep)
		}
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

// TestDropOrder repeats the blocked placement after each possible history.
// Each order shares one session and one checkpoint, so leaked state from
// previous trials is observable. The isolated result uses its own session.
func TestDropOrder(t *testing.T) {
	if testing.Short() {
		t.Skip("full placement sweeps in both directions")
	}
	want := newDropTrial(t).run(t, blockedSeed)
	t.Logf("isolated seed %d: %+v", blockedSeed, want)
	checkDropReplay(t, blockedSeed, want)
	for _, order := range []string{"ascending", "neighbours", "descending"} {
		t.Run(order, func(t *testing.T) {
			trial := newDropTrial(t)
			var got dropResult
			count := 1000
			if order == "neighbours" {
				count = 3
			}
			for i := range count {
				seed := i
				switch order {
				case "neighbours":
					seed = []int{blockedSeed - 1, blockedSeed + 1, blockedSeed}[i]
				case "descending":
					seed = 999 - i
				}
				r := trial.run(t, uint64(seed))
				if seed == blockedSeed {
					got = r
				}
			}
			t.Logf("%s seed %d: %+v", order, blockedSeed, got)
			if got != want {
				t.Fatalf("placement depends on trial order: isolated %+v, %s %+v", want, order, got)
			}
		})
	}
}
