package session

import (
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/core/contracts/physics"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/waterworks/game/settings"
)

func keeperActor(t testing.TB) *keeperRig {
	t.Helper()
	k, err := loadKeeper()
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func TestKeeperStateMachine(t *testing.T) {
	k := keeperActor(t)
	type change struct {
		Tick int
		Name string
	}
	sequence := func(carry bool) (changes []change) {
		m := Motion{Now: Stance{Graph: k.graph.Start()}}
		for tick := range 150 {
			before := k.graph.Current(&m.Now.Graph)
			speed := float32(0)
			if tick >= 10 && tick < 114 {
				speed = 1.6
				if tick >= 60 {
					speed = 4.5
				}
			}
			k.advance(&m, tick < 95 || tick >= 114, carry, speed)
			if now := k.graph.Current(&m.Now.Graph); now != before {
				changes = append(changes, change{tick, now})
			}
			if err := k.graph.Check(&m.Now.Graph); err != nil {
				t.Fatal(tick, err)
			}
		}
		return changes
	}
	want := []change{{0, "idle"}, {10, "move"}, {95, "fall"}, {114, "land"}, {122, "idle"}}
	for _, carry := range []bool{false, true} {
		for range 2 {
			if got := sequence(carry); !slices.Equal(got, want) {
				t.Fatal(got)
			}
		}
	}
}

// Walking and running share a cycle, so the feet keep alternating however
// often the speed changes, and no joint jumps.
func TestKeeperGait(t *testing.T) {
	k := keeperActor(t)
	m := Motion{Now: Stance{Graph: k.graph.Start()}}
	pose := func(n *Stance) []mgl32.Mat4 {
		p, model := k.rig.NewPose(), make([]mgl32.Mat4, len(k.rig.Joints))
		k.pose(n, p)
		k.rig.Matrices(p, model, nil)
		return model
	}
	var last uint16
	var steps, gap int
	var previous []mgl32.Mat4
	for tick := range 1200 {
		speed := float32(1.6)
		if tick%37 > 18 {
			speed = 4.5
		}
		k.advance(&m, true, false, speed)
		gap++
		if m.Footstep != 0 {
			if m.Footstep == last || gap > 24 {
				t.Fatalf("tick %d: foot %d lands after %d, %d ticks later", tick, m.Footstep, last, gap)
			}
			last, gap = m.Footstep, 0
			steps++
		}
		current := pose(&m.Now)
		for i := range previous {
			if d := current[i].Col(3).Sub(previous[i].Col(3)).Len(); d > .12 {
				t.Fatalf("tick %d: joint %d jumps %v m", tick, i, d)
			}
		}
		previous = current
	}
	if steps < 55 {
		t.Fatalf("%d steps", steps)
	}
}

// Carrying only raises the right forearm, over any other state.
func TestKeeperCarries(t *testing.T) {
	k := keeperActor(t)
	for _, speed := range []float32{0, 1.6, 4.5} {
		free := Motion{Now: Stance{Graph: k.graph.Start()}}
		carry := free
		for range 40 {
			k.advance(&free, true, false, speed)
			k.advance(&carry, true, true, speed)
		}
		if carry.Now.Graph != free.Now.Graph {
			t.Fatal("carrying changes the gait")
		}
		a, b := k.rig.NewPose(), k.rig.NewPose()
		k.pose(&free.Now, a)
		k.pose(&carry.Now, b)
		for i := range a {
			raised := k.arm[i] > 0 && b[i] == k.carry[i]
			if a[i] != b[i] && !raised {
				t.Fatalf("speed %v: joint %d moves", speed, i)
			}
		}
		if up := k.socket(&carry.Now).At(1, 3) - k.socket(&free.Now).At(1, 3); up < .1 {
			t.Fatalf("speed %v: the hand rises %v m", speed, up)
		}
	}
}

// onStairs starts a Keeper at the foot of the pump hall's west stair,
// facing up.
func onStairs(t testing.TB) (*Session, func(Frame)) {
	t.Helper()
	s, err := New(42, settings.Defaults("en"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	lowest := Block{Center: mgl32.Vec3{0, math.MaxFloat32}}
	for _, b := range s.blocks {
		if strings.HasPrefix(b.Name, "west stair") && b.Center[1] < lowest.Center[1] {
			lowest = b
		}
	}
	if lowest.Name == "" {
		t.Fatal("no west stair")
	}
	s.objects().Get(s.keeper, world.TransformComponentID).(*world.Transform).Position = mgl32.Vec3{lowest.Center[0], -4.5, lowest.Center[2] + 1.5}
	s.objects().Propagate()
	return s, func(f Frame) {
		t.Helper()
		f.Tick = s.Tick() + 1
		if err := s.Step(f); err != nil {
			t.Fatal(err)
		}
	}
}

// ankles returns the world height of both ankles and of the hips, and the
// ankles' height in the clips.
func ankles(s *Session) (feet, clip [2]float32, hips float32) {
	k, n := s.actor, &s.hall.Motion.Now
	p := k.rig.NewPose()
	k.pose(n, p)
	for i, l := range k.legs {
		feet[i] = n.Body[1] + k.rig.Global(p, l.End).Position[1]
		clip[i] = k.graph.Socket(&n.Graph, l.End).At(1, 3)
	}
	return feet, clip, n.Body[1] + k.rig.Global(p, k.feet.Pelvis).Position[1]
}

func TestKeeperFeetOnStairs(t *testing.T) {
	for _, run := range []bool{false, true} {
		s, step := onStairs(t)
		for range 30 {
			step(Frame{})
		}
		_, _, flat := ankles(s)
		_, _, last := ankles(s)
		var climb, pop, body, miss, sink float32
		check := func() {
			feet, clip, hips := ankles(s)
			pop = max(pop, mgl32.Abs(hips-last))
			body = max(body, mgl32.Abs(s.hall.Motion.Now.Body[1]-s.hall.Motion.Last.Body[1]))
			last = hips
			for i, f := range s.hall.Motion.Now.Feet {
				miss = max(miss, mgl32.Abs(feet[i]-clip[i]-f.Height))
				under := s.footing(&s.hall.Motion.Now, s.actor.legs[i].End, mgl32.Vec3{})
				sink = max(sink, under.Height-f.Height)
			}
		}
		for _, f := range []Frame{{Forward: 1, Run: run}, {Yaw: math.Pi}, {Forward: 1, Run: run}} {
			n := 1
			if f.Forward != 0 {
				n = 480
				if run {
					n = 170
				}
			}
			for range n {
				step(f)
				check()
				climb = max(climb, last-flat)
				f.Yaw = 0
			}
		}
		t.Logf("run=%t: hips climb %.3f m, at most %.3f m a tick and the body %.3f m; a foot misses by %.4f m and rises %.3f m late", run, climb, pop, body, miss, sink)
		// A riser is .176 m. The hips may not move faster than the capsule.
		if climb < 2.9 || pop > body*1.05 || miss > .005 || sink > .14 {
			t.Error("feet or hips leave the stairs")
		}
		if d := mgl32.Abs(last - flat); d > .03 {
			t.Errorf("hips end %v m off the floor they started from", d)
		}
	}
}

// Standing across a step, each foot rests on its own tread.
func TestKeeperStandsAcrossStep(t *testing.T) {
	s, step := onStairs(t)
	// Sideways on the stair, the feet are one above the other.
	for range 120 {
		step(Frame{Forward: 1})
	}
	step(Frame{Yaw: math.Pi / 2})
	levels := 0
	for range 40 {
		for range 12 {
			step(Frame{})
		}
		feet, clip, _ := ankles(s)
		sp, _ := physics.SpaceOf(s.w)
		face := mgl32.QuatRotate(-s.yaw, mgl32.Vec3{0, 1, 0})
		var ground [2]float32
		for i, l := range s.actor.legs {
			at := s.Position().Add(face.Rotate(s.actor.graph.Socket(&s.hall.Motion.Now.Graph, l.End).Col(3).Vec3()))
			at[1] = s.Position()[1] + footReach
			hit, ok := sp.RayCast(at, mgl32.Vec3{0, -1, 0}, 2*footReach, footGround)
			if !ok {
				t.Fatal("no ground")
			}
			ground[i] = hit.Point[1]
			if d := mgl32.Abs(feet[i] - clip[i] - ground[i]); d > .015 {
				t.Fatalf("foot %d is %v m off its tread at %v", i, d, s.Position())
			}
		}
		if ground[0] != ground[1] {
			levels++
		}
		step(Frame{Right: 1})
	}
	if levels < 5 {
		t.Fatalf("stood across a step %d times", levels)
	}
}

// Feet stay level at the edge of a drop and against a wall, where the steps
// stop too.
func TestKeeperAtWall(t *testing.T) {
	s, err := New(42, settings.Defaults("en"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for tick := range 300 {
		if err := s.Step(Frame{Tick: uint64(tick + 1), Right: -1}); err != nil {
			t.Fatal(err)
		}
		for _, f := range s.hall.Motion.Now.Feet {
			if d := mgl32.Abs(f.Height - s.Position()[1]); d > .02 {
				t.Fatalf("tick %d: a foot is %v m off the flat floor", tick, d)
			}
		}
	}
	if got := s.actor.graph.Current(&s.hall.Motion.Now.Graph); got != "idle" {
		t.Fatalf("the Keeper plays %s against a wall at %v", got, s.Position())
	}
}

// A restored checkpoint poses and steps like the run it was taken from.
func TestKeeperCheckpoint(t *testing.T) {
	s, step := onStairs(t)
	for range 90 {
		step(Frame{Forward: 1, Run: true})
	}
	c, err := s.Checkpoint()
	if err != nil {
		t.Fatal(err)
	}
	play := func() (Motion, tenderMotion, uint64) {
		for i := range 60 {
			step(Frame{Forward: 1, Run: i%20 < 10})
		}
		return s.hall.Motion, s.patrol.motion, s.Hash()
	}
	m, p, h := play()
	if err := s.Restore(c); err != nil {
		t.Fatal(err)
	}
	if m2, p2, h2 := play(); m2 != m || p2 != p || h2 != h {
		t.Fatal("replay from the checkpoint differs")
	}
}

// The tender walks on through the cells of its path and inspects once a
// visit.
func TestTenderAnimation(t *testing.T) {
	s, err := New(42, settings.Defaults("en"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var changes []string
	last, inspected := "", 0
	for tick := range 3000 {
		if err := s.Step(Frame{Tick: uint64(tick + 1)}); err != nil {
			t.Fatal(err)
		}
		g := &s.patrol.motion.now
		if err := s.tender.graph.Check(g); err != nil {
			t.Fatal(tick, err)
		}
		if now := s.tender.graph.Current(g); now != last {
			changes = append(changes, now)
			if now == "inspect" {
				inspected++
			}
			last = now
		}
	}
	t.Log(s.Visits(), changes)
	if inspected < 2 || len(changes) > 4*s.Visits()+4 {
		t.Fatal("the tender's states flicker")
	}
}

func TestKeeperPoseAllocations(t *testing.T) {
	s, step := onStairs(t)
	step(Frame{Forward: 1})
	a, b := make([]mgl32.Mat4, maxJoints), make([]mgl32.Mat4, maxJoints)
	if n := testing.AllocsPerRun(20, func() {
		s.KeeperPose(.5, a, b)
		s.KeeperHand(.5)
		s.TenderPose(.5, a, b)
	}); n != 0 {
		t.Fatalf("posing allocates %v times", n)
	}
}

func BenchmarkKeeperSocket(b *testing.B) {
	k := keeperActor(b)
	m := Motion{Now: Stance{Graph: k.graph.Start()}}
	k.advance(&m, true, true, 4.5)
	b.ReportAllocs()
	for b.Loop() {
		k.socket(&m.Now)
	}
}

func BenchmarkKeeperPose(b *testing.B) {
	s, step := onStairs(b)
	for range 60 {
		step(Frame{Forward: 1})
	}
	previous, current := make([]mgl32.Mat4, maxJoints), make([]mgl32.Mat4, maxJoints)
	b.ReportAllocs()
	for b.Loop() {
		s.KeeperPose(.5, previous, current)
	}
}
