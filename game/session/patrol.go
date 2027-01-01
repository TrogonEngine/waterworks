//god3:sim

package session

import (
	"context"
	"fmt"
	"math"
	"slices"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/physics"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/trogon/navigation"
	"github.com/trogonengine/waterworks/game/rooms"
)

const tenderID = "eb0a2b6e-3e8a-40f4-89f6-a78dafb987a0"

// Patrol holds only checkpointable state. Paths are immutable once joined.
type Patrol struct {
	spoken, active                  TenderLine
	stops                           [6]nav.Cell
	west                            nav.Room
	gateOpen, crossing, plannedOpen bool
	Visits, Wait, Blocked, Replans  int
	join, revision, plannedRevision uint64
	away                            bool
	waypoint, next                  int
	last                            mgl32.Vec3
	path                            nav.Path
	motion                          tenderMotion
	// Diagnostic only. Like path, the joined cells stay immutable across checkpoints.
	change PatrolChange
}

// PatrolChange explains the most recent door or residency change in shared grid
// coordinates. A zero invalidation tick means no crossing was discarded.
// A zero ready tick means no replacement for that edge has joined yet.
type PatrolChange struct {
	Region      string     `json:"region"`
	Revision    uint64     `json:"grid_revision"`
	Resident    bool       `json:"resident"`
	Cell        nav.Cell   `json:"cell"`
	Open        bool       `json:"open"`
	Changed     uint64     `json:"changed_tick"`
	Invalidated uint64     `json:"invalidated_tick"`
	Ready       uint64     `json:"ready_tick"`
	Partial     bool       `json:"partial"`
	Replacement []nav.Cell `json:"replacement"`
}

// PatrolRouteChange returns a detached snapshot for playtests and inspectors.
func (s *Session) PatrolRouteChange() PatrolChange {
	c := s.patrol.change
	c.Replacement = slices.Clone(c.Replacement)
	return c
}

const galleryDoorX = 8

func (s *Session) Init(a *core.App) error {
	group, err := a.NewTaskGroup("waterworks.paths", nil)
	s.tasks = group
	return err
}

// The hub grid is sampled at 0.5 m. Keep the outer cells one capsule
// radius inside the walls. Exclude obstacles above or below the body.
func hubCell(pos mgl32.Vec3) nav.Cell {
	return nav.Cell{X: int(math.Round(float64(pos[0]+11.5) * 2)), Z: int(math.Round(float64(pos[2]+43.9) * 2))}
}
func hubPosition(c nav.Cell) mgl32.Vec3 {
	return mgl32.Vec3{float32(float32(c.X)*.5) - 11.5, -4.5, float32(float32(c.Z)*.5) - 43.9}
}
func waypoint(i int) nav.Cell {
	return hubCell(rooms.PatrolPosition(i))
}

func (s *Session) initPatrol(blocks []Block) error {
	var solid []nav.Rect
	for _, b := range blocks {
		half := b.Size.Mul(.5)
		if b.Center[2] > -25 || b.Center[1]-half[1] >= -2.7 || b.Center[1]+half[1] <= -4.49 {
			continue
		}
		lo, hi := hubCell(b.Center.Sub(half)), hubCell(b.Center.Add(half))
		lo.X = max(0, lo.X)
		lo.Z = max(0, lo.Z)
		hi.X = min(46, hi.X)
		hi.Z = min(38, hi.Z)
		if lo.X <= hi.X && lo.Z <= hi.Z {
			solid = append(solid, nav.Rect{Min: lo, Max: hi})
		}
	}
	g, err := nav.Bake(47, 39, 1, solid)
	if err != nil {
		return err
	}
	s.grid = g
	for i := range s.patrol.stops {
		s.patrol.stops[i] = waypoint(i)
	}
	if s.gate.IsGalleryGate() {
		// The lane from the gallery landing to the hub threshold is a
		// single file passage. Its last half-metre lies under the sliding leaf.
		lane, err := nav.Bake(9, 1, 0, nil)
		if err != nil {
			return err
		}
		lane, err = lane.WithDoor(0, []nav.Cell{{X: galleryDoorX}}, false)
		if err != nil {
			return err
		}
		s.patrol.west = nav.Room{Origin: nav.Cell{X: -9, Z: hubCell(s.gate.Center).Z}, Grid: lane}
	}
	s.patrol.motion.now = s.tender.graph.Start()
	e, err := s.spawn(uuid.MustParse(tenderID), hubPosition(waypoint(5)))
	if err != nil {
		return err
	}
	body, err := s.objects().Add(e, physics.CharacterBodyComponentID)
	if err != nil {
		return err
	}
	b := body.(*physics.CharacterBody)
	b.Layer, b.Mask = 32, 3
	s.jobs = core.NewFixedJobs[nav.Path](s.tasks, s.w.Epoch, func(id uuid.UUID) bool { _, ok := s.objects().Lookup(id); return ok })
	s.w.SetCheckpointResource(s.jobs, s.jobs.Capture)
	s.w.SetCheckpointResource(&s.patrol, func() (func() error, error) {
		saved := s.patrol
		return func() error { s.patrol = saved; return nil }, nil
	})
	return s.w.AddStateHashSource("tender.route", func(h *core.StateHasher) {
		p := &s.patrol
		// Existing routes that never open dialogue retain their exact hashes.
		if p.spoken != 0 {
			h.Uint64(uint64(p.spoken))
			h.Uint64(uint64(p.active))
		}
		if p.crossing {
			h.Bool(p.plannedOpen)
			h.Uint64(p.plannedRevision)
			h.Uint64(p.revision)
			h.Bool(p.away)
			h.Int64(int64(p.stops[p.waypoint].X))
			h.Int64(int64(p.stops[p.waypoint].Z))
		}
		p.motion.now.Hash(h)
		h.Int64(int64(p.Visits))
		h.Int64(int64(p.Wait))
		h.Int64(int64(p.Blocked))
		h.Int64(int64(p.Replans))
		h.Int64(int64(p.waypoint))
		h.Int64(int64(p.next))
		for _, v := range p.last {
			h.Float32(v)
		}
		h.Int64(int64(s.jobs.Len()))
		h.Uint64(p.join)
		h.Bool(p.path.Partial)
		h.Int64(int64(len(p.path.Cells)))
		for _, c := range p.path.Cells {
			h.Int64(int64(c.X))
			h.Int64(int64(c.Z))
		}
	})
}

// TenderLine is a simulation cue. The host supplies localised text.
type TenderLine uint8

const (
	TenderGreeting TenderLine = iota + 1
	TenderCode
)

// TenderDialogue offers the next line within two metres, without crossing
// walls. Only a recorded BeginDialogue accepts it. A pilot can walk past.
func (s *Session) TenderDialogue() TenderLine {
	if s.paused || s.patrol.spoken == TenderCode || s.patrol.spoken == TenderGreeting && !s.hall.Pumps {
		return 0
	}
	feet := s.Position()
	delta := s.TenderPosition().Sub(feet)
	if delta.LenSqr() > 4 {
		return 0
	}
	space, _ := physics.SpaceOf(s.w)
	if _, blocked := space.RayCast(feet.Add(mgl32.Vec3{0, 1.2, 0}), delta, delta.Len(), 1); blocked {
		return 0
	}
	if s.patrol.spoken == 0 {
		return TenderGreeting
	}
	return TenderCode
}

// ActiveDialogue remains set until a recorded Resume, even across checkpoints.
func (s *Session) ActiveDialogue() TenderLine { return s.patrol.active }

func (s *Session) TenderPosition() mgl32.Vec3 {
	e, _ := s.objects().Lookup(uuid.MustParse(tenderID))
	return s.objects().Get(e, world.TransformComponentID).(*world.Transform).Position
}

// TenderMotion provides the patrol direction and remaining gauge visit.
func (s *Session) TenderMotion() (mgl32.Vec3, int) {
	e, _ := s.objects().Lookup(uuid.MustParse(tenderID))
	v := s.objects().Get(e, physics.CharacterBodyComponentID).(*physics.CharacterBody).Velocity
	v[1] = 0
	return v, s.patrol.Wait
}

func (s *Session) Visits() int { return s.patrol.Visits }

func (s *Session) patrolTick(ctx *core.SystemCtx, st world.Store) {
	p := &s.patrol
	id := uuid.MustParse(tenderID)
	tick := ctx.Time().Tick
	open, away := s.hall.Gallery.Gate == 60, !s.GalleryResident()
	if s.gate.IsGalleryGate() && (open != p.gateOpen || away != p.away) {
		lane, err := p.west.Grid.WithDoor(tick, []nav.Cell{{X: galleryDoorX}}, open)
		if err != nil {
			panic(err)
		}
		p.west.Grid, p.gateOpen, p.away = lane, open, away
		p.revision++
		p.change = PatrolChange{
			Region: galleryGUID, Resident: !away, Revision: p.revision,
			Cell: nav.Cell{X: p.west.Origin.X + galleryDoorX, Z: p.west.Origin.Z},
			Open: open, Changed: tick,
		}
	}
	if err := s.jobs.Join(tick, func(_ uuid.UUID, path nav.Path, err error) {
		if err != nil {
			panic(err)
		}
		p.join = 0
		p.path, p.next = path, 1
		if c := &p.change; c.Invalidated != 0 && c.Ready == 0 {
			c.Ready, c.Partial, c.Replacement = tick, path.Partial, path.Cells
		}
	}); err != nil {
		panic(err)
	}
	e, ok := st.Lookup(id)
	if !ok {
		return
	}
	pos := world.Read[world.Transform](ctx, st).Get(e).Position
	b := world.Write[physics.CharacterBody](ctx, st).Get(e)
	b.Velocity[0], b.Velocity[2] = 0, 0
	b.Velocity[1] -= float32(18 * ctx.Time().TickSeconds())
	if p.Wait > 0 {
		p.Wait--
		return
	}
	if s.jobs.Len() > 0 {
		return
	}
	// Check after joining as the leaf may have moved during the job.
	if p.crossing && (p.plannedOpen != p.gateOpen || p.plannedRevision != p.revision) {
		p.change.Invalidated = tick
		p.path = nav.Path{}
		p.next = 0
		p.Replans++
	} else if p.crossing && p.path.Partial && p.next >= len(p.path.Cells) && (!p.gateOpen || p.away) {
		return
	}
	if p.next < len(p.path.Cells) {
		point := hubPosition(p.path.Cells[p.next])
		delta := point.Sub(pos)
		delta[1] = 0
		if delta.Len() < .04 {
			p.next++
			if p.next == len(p.path.Cells) && !p.path.Partial {
				p.crossing = false
				p.Visits++
				if p.waypoint < 3 {
					p.Wait = 120
				}
				p.waypoint = (p.waypoint + 1) % 6
				p.Blocked = 0
				p.path = nav.Path{}
			}
			return
		}
		if pos.Sub(p.last).Len() < .001 {
			p.Blocked++
		} else {
			p.Blocked = 0
		}
		p.last = pos
		if p.Blocked < 120 {
			vel := delta.Normalize().Mul(1.5)
			b.Velocity[0], b.Velocity[2] = vel[0], vel[2]
			return
		}
		p.Replans++
		p.Blocked = 0
	}
	start, end := hubCell(pos), p.stops[p.waypoint]
	grid := s.grid
	if p.Replans > 0 {
		keeper := hubCell(world.Read[world.Transform](ctx, st).Get(s.keeper).Position)
		var cells []nav.Cell
		for x := -1; x <= 1; x++ {
			for z := -1; z <= 1; z++ {
				c := nav.Cell{X: keeper.X + x, Z: keeper.Z + z}
				if c != start && grid.Open(c) {
					cells = append(cells, c)
				}
			}
		}
		grid, _ = grid.WithDoor(tick, cells, false)
	}
	p.crossing = s.gate.IsGalleryGate() && (start.X < 0) != (end.X < 0)
	p.plannedOpen, p.plannedRevision = p.gateOpen, p.revision
	var seam nav.Seam
	if p.crossing {
		from, to := nav.Room{Grid: grid}, p.west
		exit := nav.Cell{Z: to.Origin.Z}
		entry := nav.Cell{X: -1, Z: exit.Z}
		// Preserve the door location for a safe partial path. No
		// gallery cells are walkable until their floor is resident.
		if p.away {
			to.Grid = nav.Grid{}
		}
		if start.X < 0 {
			from, to = to, from
			entry, exit = exit, entry
		}
		var err error
		seam, err = nav.Stitch(from, to, exit, entry)
		if err != nil {
			panic(err)
		}
	}
	crossing := p.crossing
	p.join = tick + 3
	if err := s.jobs.Async("tender.path", id, tick, 3, func(context.Context) (nav.Path, error) {
		if crossing {
			return seam.Find(start, end), nil
		}
		return grid.Find(start, end), nil
	}); err != nil {
		panic(fmt.Errorf("tender path: %w", err))
	}
}

func (s *Session) Replans() int { return s.patrol.Replans }
