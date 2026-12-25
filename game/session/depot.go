//god3:sim

package session

import (
	"crypto/sha256"
	"fmt"
	"math"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/physics"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/trogon/core/script"
	"github.com/trogonengine/trogon/navigation"
	"github.com/trogonengine/waterworks/game/objective"
	"github.com/trogonengine/waterworks/game/rooms"
)

// Room 7, the tender depot. Sixty tenders stand dormant: fifty-nine in
// charging bays and the foreman beside the raised control desk. Holding
// the main switch for SwitchHold ticks wakes them in a wave. The foreman
// then walks to the Keeper and hands over the crank for the yard's wheel.
const (
	depotGUID    = "449a27f1-c72a-5198-aa2b-4c7947cf83c6"
	DepotTenders = 60
	// SwitchHold is the held interaction on the main switch.
	SwitchHold = 90
	// WakeStagger separates neighbouring tenders in the wave.
	WakeStagger = 6
	// The tender clips, checked against the baked rig by the tests.
	WakeTicks  = 60
	IdleTicks  = 120
	GiveTicks  = 60
	giveCrank  = 36       // the give clip's release marker
	foremanRun = 3.0 / 60 // the foreman hurries
	// ForemanReach is the hand-over distance between the two feet.
	ForemanReach = .95
	replanTicks  = 10
)

type TenderState uint8

const (
	TenderDormant TenderState = iota
	TenderWaking
	TenderAwake
	tenderStates
)

type tenderEvent uint8

const (
	eventWake tenderEvent = iota
	eventWoken
	tenderEvents
)

// TenderMachine is each tender's state machine. A missing transition
// leaves the tender in its state.
type TenderMachine struct {
	next [tenderStates][tenderEvents]TenderState
	has  [tenderStates][tenderEvents]bool
}

func newTenderMachine() TenderMachine {
	var m TenderMachine
	m.add(TenderDormant, eventWake, TenderWaking)
	m.add(TenderWaking, eventWoken, TenderAwake)
	return m
}
func (m *TenderMachine) add(from TenderState, e tenderEvent, to TenderState) {
	m.next[from][e], m.has[from][e] = to, true
}

// Tender is a tender's checkpointed state. Ticks counts in the current
// clip. An awake tender loops awake_idle from its own phase.
type Tender struct {
	State TenderState
	Ticks uint16
}

// Foreman is the walking tender. Its path is planned from From to Goal
// and rebuilt from them after a restore.
type Foreman struct {
	Pos              mgl32.Vec3
	Yaw              float32
	From, Goal       nav.Cell
	Next, Replan     int
	Give             int
	Planned, Partial bool
}

// Depot is the resumable state of room 7. Wave counts ticks since the
// switch was thrown; zero means not thrown.
type Depot struct {
	Hold, Wave int
	Tenders    [DepotTenders]Tender
	Foreman    Foreman
	Crank      bool
}

func (d *Depot) Thrown() bool { return d.Wave > 0 }

// Awake counts the tenders that took their wake transition.
func (d *Depot) Awake() int {
	n := 0
	for _, t := range d.Tenders {
		if t.State != TenderDormant {
			n++
		}
	}
	return n
}

// Idle counts the tenders looping awake_idle.
func (d *Depot) Idle() int {
	n := 0
	for _, t := range d.Tenders {
		if t.State == TenderAwake {
			n++
		}
	}
	return n
}

func (d *Depot) hash(h *core.StateHasher) {
	h.Int64(int64(d.Hold))
	h.Int64(int64(d.Wave))
	for _, t := range d.Tenders {
		h.Uint64(uint64(t.State)<<16 | uint64(t.Ticks))
	}
	f := &d.Foreman
	for _, v := range f.Pos {
		h.Float32(v)
	}
	h.Float32(f.Yaw)
	h.Int64(int64(f.Goal.X))
	h.Int64(int64(f.Goal.Z))
	h.Int64(int64(f.From.X))
	h.Int64(int64(f.From.Z))
	h.Int64(int64(f.Next))
	h.Int64(int64(f.Replan))
	h.Int64(int64(f.Give))
	h.Bool(f.Planned)
	h.Bool(d.Crank)
}

// The depot's floor, its control desk and the bays.
const (
	depotMinX, depotMinZ float32 = -4, -66.6
	depotMaxX, depotMaxZ float32 = 24, -46.6
)

const depotFloor = -4.5

// SwitchPosition is the main switch's handle on the control desk.
func SwitchPosition() mgl32.Vec3 { return mgl32.Vec3{10, -2.55, -65.75} }

// ForemanStand is where the foreman waits, beside the desk.
func ForemanStand() mgl32.Vec3 { return mgl32.Vec3{13, depotFloor, -65} }

// TenderOrder returns the wave order of tender i: the foreman first,
// then the bays from the desk's row southwards, west to east.
func TenderOrder(i int) int { return i }

// BayPosition returns a bay tender's feet, facing south into its aisle.
// Tender 0 is the foreman; its bay, the first on the row by the desk, is empty.
func BayPosition(i int) mgl32.Vec3 {
	row := 2 - i/20
	k := i % 20
	x := -4 + .6 + float32(1.2*float32(k))
	if k >= 10 {
		x = 12 + .6 + float32(1.2*float32(k-10))
	}
	front := -50 - float32(5*float32(row))
	return mgl32.Vec3{x, depotFloor, front - .6}
}

// DepotTenderPosition is where depot tender i stands now.
func (s *Session) DepotTenderPosition(i int) mgl32.Vec3 {
	if i == 0 {
		return s.hall.Depot.Foreman.Pos
	}
	return BayPosition(i)
}

// TenderID names tender i's entity.
func TenderID(i int) uuid.UUID {
	h := sha256.Sum256([]byte{'w', 'w', '.', 't', 'e', 'n', 'd', 'e', 'r', byte(i)})
	id := uuid.UUID(h[:16])
	id[6] = id[6]&15 | 0x80
	id[8] = id[8]&63 | 0x80
	return id
}

func (s *Session) Depot() Depot { return s.hall.Depot }
func (s *Session) DepotLoaded() bool {
	return s.depot.loaded
}

type depotRuntime struct {
	loaded   bool
	grid     nav.Grid
	machines [DepotTenders]TenderMachine
	frozen   bool // test hook: the foreman never replans
	path     nav.Path
}

// replan rebuilds the foreman's checkpointed plan.
func (s *Session) replanForeman() {
	f := &s.hall.Depot.Foreman
	s.depot.path = nav.Path{}
	if s.depot.loaded && f.Planned {
		s.depot.path = s.depot.grid.Find(f.From, f.Goal)
	}
}

func inDepot(p mgl32.Vec3) bool {
	return p[0] > depotMinX && p[0] < depotMaxX && p[2] > depotMinZ && p[2] < depotMaxZ && p[1] < 0
}

// DepotCell maps a position to the foreman's 0.5 m grid.
func DepotCell(p mgl32.Vec3) nav.Cell {
	return nav.Cell{X: int(math.Floor(float64(p[0]-depotMinX) * 2)), Z: int(math.Floor(float64(p[2]-depotMinZ) * 2))}
}
func DepotCellPosition(c nav.Cell) mgl32.Vec3 {
	return mgl32.Vec3{depotMinX + .25 + float32(.5*float32(c.X)), depotFloor, depotMinZ + .25 + float32(.5*float32(c.Z))}
}

const depotW, depotH = 56, 40

func (s *Session) initDepot(blocks []Block) error {
	var solid []nav.Rect
	for _, b := range blocks {
		if b.Room != uuid.MustParse(depotGUID) {
			continue
		}
		half := b.Size.Mul(.5)
		if b.Center[1]-half[1] >= depotFloor+1.8 || b.Center[1]+half[1] <= depotFloor+.01 {
			continue
		}
		if r, ok := depotRect(b.Center.Sub(half), b.Center.Add(half)); ok {
			solid = append(solid, r)
		}
	}
	if solid == nil {
		return nil
	}
	for i := 1; i < DepotTenders; i++ {
		p := BayPosition(i)
		r, _ := depotRect(p.Sub(mgl32.Vec3{.5, 0, .55}), p.Add(mgl32.Vec3{.5, 0, .55}))
		solid = append(solid, r)
	}
	g, err := nav.Bake(depotW, depotH, 1, solid)
	if err != nil {
		return err
	}
	s.depot.grid = g
	s.depot.loaded = true
	for i := range s.depot.machines {
		s.depot.machines[i] = newTenderMachine()
	}
	s.hall.Depot.Foreman.Pos = ForemanStand()
	s.hall.Depot.Foreman.Goal = nav.Cell{X: -1, Z: -1}
	st := s.objects()
	for i := range DepotTenders {
		p := s.DepotTenderPosition(i)
		e, err := s.spawn(TenderID(i), p)
		if err != nil {
			return err
		}
		raw, err := st.Add(e, physics.ColliderComponentID)
		if err != nil {
			return err
		}
		c := raw.(*physics.Collider)
		c.Center, c.HalfExtents = mgl32.Vec3{0, .6, 0}, mgl32.Vec3{.3, .6, .3}
		if i == 0 {
			c.Motion = physics.MotionKinematic
		}
	}
	return nil
}

// depotRect covers the cells a box overlaps; walls outside the floor are dropped.
func depotRect(lo, hi mgl32.Vec3) (nav.Rect, bool) {
	a, b := DepotCell(lo), DepotCell(hi.Sub(mgl32.Vec3{.001, 0, .001}))
	a.X, a.Z = max(0, a.X), max(0, a.Z)
	b.X, b.Z = min(depotW-1, b.X), min(depotH-1, b.Z)
	return nav.Rect{Min: a, Max: b}, a.X <= b.X && a.Z <= b.Z
}

// AtSwitch reports the Keeper in reach of the main switch, facing it.
func (s *Session) AtSwitch() bool { return s.atSwitch(s.Position()) }
func (s *Session) atSwitch(feet mgl32.Vec3) bool {
	if !s.depot.loaded || s.hall.Depot.Thrown() {
		return false
	}
	d := SwitchPosition().Sub(feet.Add(mgl32.Vec3{0, 1.2, 0}))
	return d.Len() < 1.6 && feet[1] > depotFloor+.9
}

// depotTick runs in the mechanisms system before the scripts resume.
func (s *Session) depotTick(st world.Store, tr world.View[world.Transform, *world.Transform], feet mgl32.Vec3) {
	if !s.depot.loaded {
		return
	}
	d := &s.hall.Depot
	if d.Thrown() {
		d.Wave++
	} else {
		var finished bool
		d.Hold, finished = objective.Hold(d.Hold, SwitchHold, s.atSwitch(feet), s.frame.Hold)
		if finished {
			d.Wave = 1
		}
	}
	// The foreman sets off once the whole wave is awake.
	if d.Idle() == DepotTenders {
		s.foremanTick(feet)
	}
	if e, ok := st.Lookup(TenderID(0)); ok {
		tr.Get(e).Position = d.Foreman.Pos
	}
}

func (s *Session) foremanTick(feet mgl32.Vec3) {
	d := &s.hall.Depot
	f := &d.Foreman
	// After the hand-over the foreman walks back to its stand.
	home := d.Crank && f.Give >= GiveTicks
	if home {
		feet = ForemanStand()
	}
	gap := feet.Sub(f.Pos)
	level := float32(math.Abs(float64(gap[1]))) < .3
	gap[1] = 0
	if !home && (f.Give > 0 || level && gap.Len() <= ForemanReach) {
		// The give clip plays out even if the Keeper steps back.
		f.Give++
		if f.Give == giveCrank {
			d.Crank = true
		}
		if gap.Len() > .01 {
			f.Yaw = float32(math.Atan2(float64(-gap[0]), float64(-gap[2])))
		}
		return
	}
	if !inDepot(feet) {
		return
	}
	goal := DepotCell(feet)
	f.Replan = max(0, f.Replan-1)
	if (!f.Planned || goal != f.Goal && !s.depot.frozen) && f.Replan == 0 {
		f.From, f.Goal, f.Next, f.Planned, f.Replan = DepotCell(f.Pos), goal, 1, true, replanTicks
		s.replanForeman()
		f.Partial = s.depot.path.Partial
	}
	path := s.depot.path.Cells
	// Close the last metre directly when the Keeper stands on open floor.
	target := f.Pos
	switch {
	case f.Next < len(path):
		target = DepotCellPosition(path[f.Next])
		if f.Next == len(path)-1 && !f.Partial && level {
			target = feet
		}
	case !f.Partial && level && len(path) > 0:
		target = feet
	}
	step := target.Sub(f.Pos)
	step[1] = 0
	if dist := step.Len(); dist > 1e-4 {
		move := min(dist, float32(foremanRun))
		if target == feet && !home {
			move = min(move, max(0, dist-ForemanReach+.05))
		}
		f.Pos = f.Pos.Add(step.Mul(move / dist))
		f.Yaw = float32(math.Atan2(float64(-step[0]), float64(-step[2])))
		if dist <= foremanRun && f.Next < len(path) {
			f.Next++
		}
	} else if f.Next < len(path) {
		f.Next++
	}
}

// ForemanMoving reports the foreman walking, for the presentation.
func (s *Session) ForemanMoving() bool {
	f := s.hall.Depot.Foreman
	walking := f.Give == 0 || f.Give >= GiveTicks && f.Pos != ForemanStand()
	return s.hall.Depot.Idle() == DepotTenders && walking && f.Planned && (f.Next < len(s.depot.path.Cells) || f.Pos != ForemanStand())
}

// startTenders starts one script per tender. Each reads only its own
// checkpointed state, so a restore restarts it mid-clip.
func (s *Session) startTenders() {
	if !s.depot.loaded {
		return
	}
	for i := range DepotTenders {
		s.scripts.Start(TenderID(i), "depot.tender", func(c *script.Ctx) {
			d := &s.hall.Depot
			for {
				t := &d.Tenders[i]
				switch t.State {
				case TenderDormant:
					if d.Thrown() && d.Wave-1 >= WakeStagger*TenderOrder(i) {
						s.tenderEvent(i, eventWake)
					}
				case TenderWaking:
					t.Ticks++
					if t.Ticks >= WakeTicks {
						s.tenderEvent(i, eventWoken)
					}
				case TenderAwake:
					t.Ticks = (t.Ticks + 1) % IdleTicks
				}
				c.WaitTicks(1)
			}
		})
	}
}

func (s *Session) tenderEvent(i int, e tenderEvent) {
	t := &s.hall.Depot.Tenders[i]
	m := &s.depot.machines[i]
	if !m.has[t.State][e] {
		return
	}
	t.State, t.Ticks = m.next[t.State][e], 0
	if t.State == TenderAwake {
		// Each tender idles at its own phase.
		t.Ticks = uint16(i * 37 % IdleTicks)
	}
}

// LiveScripts counts the scheduled routines.
func (s *Session) LiveScripts() int { return s.scripts.Len() }

// Start is a named spawn a scenario may use before its first tick.
type Start struct {
	Feet mgl32.Vec3
	Yaw  float32
}

// StartPosition returns a named spawn, or nil.
func StartPosition(name string) *Start {
	switch name {
	case "depot-door":
		return &Start{mgl32.Vec3{6, depotFloor, -47.4}, 0}
	case "gate":
		return &Start{rooms.GateStart(), 0}
	case "yard-crank":
		// The finale's set-up: at the wheel with the depot's crank.
		return &Start{rooms.WheelStand(), math.Pi / 2}
	}
	return nil
}

// PlaceKeeper moves the Keeper to a named spawn. It is set-up, so it is
// refused once the simulation has stepped.
func (s *Session) PlaceKeeper(name string) error {
	start := StartPosition(name)
	if start == nil || s.Tick() != 0 || s.SimulationTick() != 0 {
		return fmt.Errorf("cannot start at %q at tick %d", name, s.Tick())
	}
	if s.startName == "yard-crank" {
		s.hall.Depot.Crank = false
	}
	s.startName = name
	s.objects().Get(s.keeper, world.TransformComponentID).(*world.Transform).Position = start.Feet
	s.yaw = start.Yaw
	if name == "yard-crank" {
		s.hall.Depot.Crank = true
	}
	s.objects().Propagate()
	return nil
}

// InDepot reports whether the block belongs to room 7.
func (b Block) InDepot() bool { return b.Room == uuid.MustParse(depotGUID) }

// DepotVisible reports whether room 7 can be seen from feet: from the depot
// and from the pump hall, whose north corridor leads to the depot's door.
// The map room and the stair share walls with neither opening, and the
// stair looks into the pump hall from far above the corridor.
func DepotVisible(feet mgl32.Vec3) bool {
	inDepot := feet[0] > depotMinX-.2 && feet[0] < depotMaxX+.2 && feet[2] > depotMinZ-.2 && feet[2] < depotMaxZ+.2
	inHall := feet[0] > -12.2 && feet[0] < 16.2 && feet[2] > -45.7 && feet[2] < -24.3
	return inDepot || inHall
}
