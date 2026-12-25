package session

import (
	"fmt"
	"math"
	"math/rand/v2"
	"strings"
	"testing"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/core/contracts/physics"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/waterworks/game/settings"
)

// The sluice's walkable meshes are boxes pitched around X. Project their
// top faces independently of the character controller and OnFloor.
type sluiceFace struct {
	name                string
	top                 mgl32.Vec3
	halfX, halfZ, slope float32
}

func sluiceFloors(t *testing.T, s *Session) []sluiceFace {
	t.Helper()
	var faces []sluiceFace
	id := uuid.MustParse(sluiceGUID)
	for _, b := range s.Blocks() {
		if b.Room != id {
			continue
		}
		switch b.Name {
		case "upper landing", "mid landing", "west landing", "lower landing", "east ramp", "drain ramp", "drain platform", "chute", "tall step", "fuse ledge", "ramp footing":
		default:
			if !strings.HasPrefix(b.Name, "stair ") && !strings.HasPrefix(b.Name, "ledge step ") {
				continue
			}
		}
		n := b.Rotation.Rotate(mgl32.Vec3{0, 1, 0})
		top := b.Center.Add(n.Mul(b.Size[1] / 2))
		faces = append(faces, sluiceFace{b.Name, top, b.Size[0] / 2, b.Size[2] * n[1] / 2, -n[2] / n[1]})
	}
	if len(faces) != 40 {
		t.Fatalf("unexpected sluice face count %d", len(faces))
	}
	return faces
}

func floorUnder(faces []sluiceFace, p mgl32.Vec3) (float32, string) {
	// At the gap in the balustrade the capsule bridges the 40 cm
	// between lanes. Require at least the lower of the two adjacent tops.
	if p[0] > -.2 && p[0] < .2 && p[2] < -7.2 && p[2] > -15.7 {
		p[0] = -.21
		west, _ := floorUnder(faces, p)
		p[0] = .21
		east, _ := floorUnder(faces, p)
		return min(west, east), "between lanes"
	}
	y, name := float32(-5), ""
	for _, f := range faces {
		dx, dz := p[0]-f.top[0], p[2]-f.top[2]
		// Close sub-millimetre rounding gaps where adjacent meshes meet.
		const epsilon = .00001
		if dx < -f.halfX-epsilon || dx > f.halfX+epsilon || dz < -f.halfZ-epsilon || dz > f.halfZ+epsilon {
			continue
		}
		if top := f.top[1] + dz*f.slope; top > y {
			y, name = top, f.name
		}
	}
	return y, name
}

func sluiceStart(t *testing.T) *Session {
	t.Helper()
	s, err := New(42, settings.Defaults("en"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	// Start inside room 2 at the upper landing. Only the movement inputs
	// vary by seed. Use the normal play physics and fixed tick from here.
	s.objects().Get(s.keeper, world.TransformComponentID).(*world.Transform).Position = mgl32.Vec3{0, 0, -5.6}
	if err := s.Step(Frame{Tick: 1}); err != nil {
		t.Fatal(err)
	}
	return s
}

// A 30 cm radius capsule can bridge a missing 28 cm tread. Also probe the
// centre of every authored tread so loss of its collider cannot go unseen.
func missingTread(s *Session) string {
	space, _ := physics.SpaceOf(s.w)
	for _, b := range s.Blocks() {
		if b.Room != uuid.MustParse(sluiceGUID) || !strings.HasPrefix(b.Name, "stair ") {
			continue
		}
		origin := b.Center.Add(mgl32.Vec3{0, b.Size[1]/2 + .1, 0})
		hit, ok := space.RayCast(origin, mgl32.Vec3{0, -1, 0}, .15, 1)
		if !ok || hit.Entity != b.ID {
			return b.Name
		}
	}
	return ""
}

func TestSluiceFallthroughMissingTread(t *testing.T) {
	s := sluiceStart(t)
	if name := missingTread(s); name != "" {
		t.Fatalf("missing %s before mutation", name)
	}
	for _, b := range s.Blocks() {
		if b.Name == "stair 06" {
			e, _ := s.objects().Lookup(b.ID)
			if err := s.objects().Remove(e, physics.ColliderComponentID); err != nil {
				t.Fatal(err)
			}
			break
		}
	}
	if err := s.Step(Frame{Tick: 2}); err != nil {
		t.Fatal(err)
	}
	if name := missingTread(s); name != "stair 06" {
		t.Fatalf("removed stair 06, detected %q", name)
	}
}

func TestSluiceFallthrough(t *testing.T) {
	// The race detector looks for data races, which every seed exercises
	// alike. 1000 seeds under it took 452 s with lavapipe loading the CPU,
	// most of the package's 10-minute default timeout; 100 take a tenth.
	seeds := 1000
	switch {
	case testing.Short():
		seeds = 12
	case raceDetector:
		seeds = 100
	}
	const workers = 4
	t.Run("refgame.r2.fallthrough", func(t *testing.T) {
		for worker := range workers {
			t.Run(fmt.Sprintf("shard-%d", worker), func(t *testing.T) {
				t.Parallel()
				s := sluiceStart(t)
				faces := sluiceFloors(t, s)
				if name := missingTread(s); name != "" {
					t.Fatal("missing collider", name)
				}
				cp, err := s.Checkpoint()
				if err != nil {
					t.Fatal(err)
				}
				var worst float32
				visits := map[string]int{}
				for seed := worker; seed < seeds; seed += workers {
					if err := s.Restore(cp); err != nil {
						t.Fatal(err)
					}
					worst = max(worst, sluiceWalk(t, s, faces, seed, visits))
				}
				t.Logf("%d ticks, maximum depth %.6f m, visits %v", 1200*seeds/workers, worst, visits)
			})
		}
	})
}

func sluiceWalk(t *testing.T, s *Session, faces []sluiceFace, seed int, visits map[string]int) float32 {
	rng := rand.New(rand.NewPCG(uint64(seed), 42))
	var worst float32
	var f Frame
	left := 0
	for tick := range 1200 {
		// Hold each direction for 12–60 ticks. Reflect at the exits
		// so every sampled tick exercises this room.
		if left == 0 {
			sin, cos := math.Sincos(rng.Float64() * 2 * math.Pi)
			f = Frame{Right: float32(sin), Forward: float32(cos), Run: rng.IntN(2) == 0}
			left = 12 + rng.IntN(49)
		}
		p := s.Position()
		if p[2] > -5.25 && f.Forward < 0 || p[2] < -23.65 && f.Forward > 0 {
			f.Forward = -f.Forward
		}
		left--
		f.Tick = s.Tick() + 1
		if err := s.Step(f); err != nil {
			t.Fatalf("seed %d tick %d: %v", seed, tick+1, err)
		}
		p = s.Position()
		if !(p[2] >= -24.2 && p[2] <= -4.2 && p[0] >= -3 && p[0] <= 3) {
			t.Fatalf("seed %d tick %d left sluice: %v", seed, tick+1, p)
		}
		y, name := floorUnder(faces, p)
		if name == "" {
			t.Fatalf("seed %d tick %d no floor at %v", seed, tick+1, p)
		}
		visits[name]++
		depth := y - p[1]
		if !(depth <= .05) {
			t.Fatalf("seed %d tick %d feet %v %.5f m below %s at %.5f", seed, tick+1, p, depth, name, y)
		}
		worst = max(worst, depth)
	}
	return worst
}
