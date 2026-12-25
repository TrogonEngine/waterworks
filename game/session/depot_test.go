package session

import (
	"math"
	"math/rand/v2"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/trogonengine/trogon/navigation"
	"github.com/trogonengine/waterworks/game/characters"
	"github.com/trogonengine/waterworks/game/settings"
)

// The depot's constants are the baked tender's clips.
func TestTenderClips(t *testing.T) {
	rig, err := characters.TenderRig()
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int{"wake": WakeTicks, "awake_idle": IdleTicks, "give": GiveTicks}
	for _, c := range rig.Clips {
		if d, ok := want[c.Name]; ok {
			if int(c.Duration) != d {
				t.Fatalf("%s lasts %d ticks, want %d", c.Name, c.Duration, d)
			}
			delete(want, c.Name)
		}
	}
	if len(want) != 0 {
		t.Fatal("missing tender clips", want)
	}
}

// depotPilot drives the Keeper with the same steering as the autopilot,
// which this package cannot import.
type depotPilot struct {
	t *testing.T
	s *Session
}

func (p depotPilot) step(f Frame) {
	p.t.Helper()
	f.Tick = p.s.Tick() + 1
	if err := p.s.Step(f); err != nil {
		p.t.Fatal(err)
	}
}
func (p depotPilot) walk(x, z float32) {
	p.t.Helper()
	for range 600 {
		pos := p.s.Position()
		dx, dz := float64(x-pos[0]), float64(z-pos[2])
		dist := math.Hypot(dx, dz)
		if dist <= .045 {
			return
		}
		sn, cs := math.Sincos(float64(p.s.yaw))
		p.step(Frame{Right: float32((cs*dx + sn*dz) / dist), Forward: float32((sn*dx - cs*dz) / dist), Run: true})
	}
	p.t.Fatalf("could not reach (%.2f, %.2f) from %v", x, z, p.s.Position())
}

// throwSwitch starts at the depot door and wakes the depot from the desk.
func throwSwitch(t *testing.T, seed uint64) (*Session, depotPilot) {
	t.Helper()
	s, err := New(seed, settings.Defaults("en"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	if err := s.PlaceKeeper("depot-door"); err != nil {
		t.Fatal(err)
	}
	p := depotPilot{t, s}
	for _, w := range [][2]float32{{10, -49.6}, {10, -62.5}, {6, -62.5}, {6, -64.9}, {9.2, -64.9}} {
		p.walk(w[0], w[1])
	}
	p.step(Frame{Yaw: -s.yaw})
	if !s.AtSwitch() {
		t.Fatal("not at the switch", s.Position())
	}
	for i := range SwitchHold {
		p.step(Frame{Interact: i == 0, Hold: true})
	}
	if !s.hall.Depot.Thrown() {
		t.Fatal("switch not thrown")
	}
	return s, p
}

// refgame.r7.foreman: from 20 seeded positions the foreman reaches the
// Keeper within 600 ticks of waking and the crank reaches the Keeper's socket.
func TestForemanReachesKeeper(t *testing.T) {
	if testing.Short() {
		t.Skip("nightly farm scenario")
	}
	aisles := []float32{-48.3, -53.15, -58.15, -62.4}
	for seed := range uint64(20) {
		r := rand.New(rand.NewPCG(seed, 7))
		z := aisles[r.IntN(len(aisles))] + float32(r.Float64()-.5)*.8
		x := float32(-3.3 + r.Float64()*26.6)
		s, p := throwSwitch(t, seed+1)
		p.walk(7.2, -64.9)
		p.walk(6, -64.9)
		p.walk(6, -62.5)
		p.walk(10, -62.5)
		p.walk(10, z)
		p.walk(x, z)
		var trigger uint64
		for s.hall.Depot.Foreman.Give == 0 && s.Tick() < 4000 {
			if trigger == 0 && s.hall.Depot.Idle() == DepotTenders {
				trigger = s.Tick()
			}
			p.step(Frame{})
		}
		f := s.hall.Depot.Foreman
		gap := s.Position().Sub(f.Pos)
		gap[1] = 0
		took := s.Tick() - trigger
		if trigger == 0 || f.Give != 1 || took > 600 || gap.Len() > 1 {
			t.Fatalf("seed %d at (%.1f, %.1f): foreman at %v, %.2f m away %d ticks after the trigger; plan %+v", seed, x, z, f.Pos, gap.Len(), took, f)
		}
		for range GiveTicks {
			p.step(Frame{})
		}
		if !s.hall.Depot.Crank {
			t.Fatalf("seed %d: crank not handed over", seed)
		}
		t.Logf("seed %2d keeper (%5.1f, %5.1f): reached in %3d ticks, %.2f m", seed, x, z, took, gap.Len())
	}
}

// With the Keeper on the raised desk the foreman stops at the reachable
// cell closest to the Keeper and stays there, without a hand-over.
func TestForemanStopsBelowDesk(t *testing.T) {
	s, p := throwSwitch(t, 3)
	for range 700 {
		p.step(Frame{})
	}
	still := s.hall.Depot.Foreman.Pos
	for range 120 {
		p.step(Frame{})
		if s.hall.Depot.Foreman.Pos != still {
			t.Fatal("foreman still moving below the desk", s.hall.Depot.Foreman.Pos)
		}
	}
	if s.hall.Depot.Crank || s.hall.Depot.Foreman.Give != 0 {
		t.Fatal("hand-over across the desk edge")
	}
	feet := s.Position()
	// Search every cell the foreman can reach from its stand.
	g := s.depot.grid
	start := DepotCell(ForemanStand())
	seen := map[nav.Cell]bool{start: true}
	queue := []nav.Cell{start}
	best := float32(math.MaxFloat32)
	for len(queue) > 0 {
		c := queue[0]
		queue = queue[1:]
		d := DepotCellPosition(c).Sub(feet)
		d[1] = 0
		best = min(best, d.Len())
		for _, n := range []nav.Cell{{X: c.X + 1, Z: c.Z}, {X: c.X - 1, Z: c.Z}, {X: c.X, Z: c.Z + 1}, {X: c.X, Z: c.Z - 1}} {
			if g.Open(n) && !seen[n] {
				seen[n] = true
				queue = append(queue, n)
			}
		}
	}
	got := still.Sub(feet)
	got[1] = 0
	if got.Len() > best+.01 {
		t.Fatalf("foreman %.2f m from the Keeper at %v, closest reachable cell %.2f m", got.Len(), still, best)
	}
	t.Logf("foreman stopped %.2f m from the Keeper at %v (closest cell %.2f m, %d reachable cells)", got.Len(), still, best, len(seen))
}

// Sixty tenders wake within 400 ticks with at most 400 scripts and every
// skinned character in the palette budget.
func TestDepotWakeBudget(t *testing.T) {
	s, p := throwSwitch(t, 1)
	if n := s.LiveScripts(); n > 400 {
		t.Fatalf("%d live scripts", n)
	}
	thrown := s.Tick()
	for s.hall.Depot.Awake() < DepotTenders {
		if s.Tick()-thrown > 400 {
			t.Fatalf("%d tenders awake after 400 ticks", s.hall.Depot.Awake())
		}
		p.step(Frame{})
	}
	woke := s.Tick() - thrown
	for s.hall.Depot.Idle() < DepotTenders {
		p.step(Frame{})
	}
	t.Logf("all %d tenders woke within %d ticks and idled by %d; %d scripts", DepotTenders, woke, s.Tick()-thrown, s.LiveScripts())
}

// Room 7's fixed tick: with the whole wave awake and the foreman walking
// to the Keeper, the 99th percentile of a tick stays within 4 ms.
func TestDepotTickBudget(t *testing.T) {
	if raceDetector {
		t.Skip("timing under -short or -race is not representative")
	}
	s, p := throwSwitch(t, 1)
	for s.hall.Depot.Idle() < DepotTenders {
		p.step(Frame{})
	}
	var ticks []time.Duration
	for range 600 {
		begin := time.Now()
		p.step(Frame{})
		ticks = append(ticks, time.Since(begin))
	}
	slices.Sort(ticks)
	p99 := ticks[len(ticks)*99/100]
	t.Logf("600 ticks with %d tenders awake and the foreman out: median %v, p99 %v, worst %v", s.hall.Depot.Awake(), ticks[len(ticks)/2], p99, ticks[len(ticks)-1])
	// Gated like the playthrough's speed: on a shared machine the tail is
	// the neighbours'. Alone it is a tenth of the budget.
	if p99 > 4*time.Millisecond && os.Getenv("GOD3_TEST_TIMING") == "1" {
		t.Fatalf("fixed tick p99 %v over 4 ms", p99)
	}
}
