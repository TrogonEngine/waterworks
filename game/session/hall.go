//god3:sim

package session

import (
	"math"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/animation"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/physics"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/trogon/core/script"
	"github.com/trogonengine/waterworks/game/objective"
)

// Hall is the resumable state of the entry hall mechanisms. Door is
// measured in ticks of travel, so reversing it never accumulates drift.
type Hall struct {
	FuseRoom           uuid.UUID // zero while carried in level scope
	Dropped            mgl32.Vec3
	Motion             Motion
	Valves             Valves
	Store              StoreState
	Gallery            Gallery
	MapGate            int
	Depot              Depot
	Yard               Yard
	Powered, OnPlate   bool
	Carrying, Pumps    bool
	Lever, Door, Delay int
}

func (s *Session) Hall() Hall { return s.hall }
func (s *Session) DoorPosition() mgl32.Vec3 {
	pos := s.doorOrigin
	pos[0] += float32(2.1*float32(s.hall.Door)) / 60
	return pos
}

const (
	sluiceGUID = "47faa1c7-c2af-52d0-ae45-818c0b6c89ea"
	pumpsGUID  = "12eaf527-2ee2-5c2b-9288-764cb7797f9a"
	doorID     = "337e0d4d-3389-4349-8933-b29e693fc202"
	plateID    = "ffe1f587-1135-4640-bacc-6aecd73828a9"
	breakerID  = "36397b2b-29a2-45b9-a8fd-f22ac99f5efb"
)

func (s *Session) initHall() error {
	s.hall.FuseRoom = uuid.MustParse(sluiceGUID)
	for _, spec := range []struct {
		id          string
		pos, half   mgl32.Vec3
		layer, mask uint32
		trigger     bool
	}{
		{plateID, mgl32.Vec3{0, .75, -2.9}, mgl32.Vec3{1, .75, .8}, 8, 2, true},
		{breakerID, mgl32.Vec3{3.95, 1.2, -1}, mgl32.Vec3{.09, .32, .22}, 4, 0, false},
	} {
		e, err := s.spawn(uuid.MustParse(spec.id), spec.pos)
		if err != nil {
			return err
		}
		raw, err := s.objects().Add(e, physics.ColliderComponentID)
		if err != nil {
			return err
		}
		c := raw.(*physics.Collider)
		c.HalfExtents, c.Layer, c.Mask, c.Trigger = spec.half, spec.layer, spec.mask, spec.trigger
	}
	s.restartDoors()
	s.w.SetCheckpointResource[*Hall](&s.hall, func() (func() error, error) {
		saved := s.hall
		return func() error { s.hall = saved; s.restartDoors(); return nil }, nil
	})
	return s.w.AddStateHashSource("hall", func(h *core.StateHasher) {
		s.hall.Motion.hash(h)
		h.Int64(int64(s.hall.Valves.Progress))
		h.Int64(int64(s.hall.Valves.Reset))
		h.Int64(int64(s.hall.Valves.Gate))
		h.Int64(int64(s.hall.MapGate))
		h.Bool(s.hall.Powered)
		h.Bool(s.hall.OnPlate)
		h.Bool(s.hall.Carrying)
		if s.hall.Dropped != (mgl32.Vec3{}) {
			for _, v := range s.hall.Dropped {
				h.Float32(v)
			}
		}
		h.Bool(s.hall.Pumps)
		h.Int64(int64(s.hall.Lever))
		h.Int64(int64(s.hall.Door))
		h.Int64(int64(s.hall.Delay))
		for _, n := range s.hall.Store.Doors {
			h.Int64(int64(n))
		}
		h.Bool(s.hall.Store.ToStore)
		h.UUID(s.hall.Store.Carry)
		h.Bool(s.hall.Store.Analysed)
		if s.hall.Store.Spent != 0 {
			h.Uint64(uint64(s.hall.Store.Spent))
		}
		s.hall.Depot.hash(h)
		s.hall.Yard.hash(h)
		g := s.hall.Gallery
		h.Int64(int64(g.Gate))
		for i := range g.Dial {
			h.Int64(int64(g.Dial[i]))
			h.Int64(int64(g.Columns[i]))
			h.Int64(int64(g.Wait[i]))
		}
	})
}

func (s *Session) CanPull() bool {
	return s.canPull(s.Position())
}
func (s *Session) canPull(feet mgl32.Vec3) bool {
	if s.hall.Powered || s.hall.Lever != 0 {
		return false
	}
	sp, _ := physics.SpaceOf(s.w)
	sn, cs := math.Sincos(float64(s.yaw))
	hit, ok := sp.SphereCast(feet.Add(mgl32.Vec3{0, 1.2, 0}), .23, mgl32.Vec3{float32(sn), 0, -float32(cs)}, 1.6, 5)
	return ok && hit.Entity == uuid.MustParse(breakerID)
}

func (s *Session) mechanisms(ctx *core.SystemCtx, w *core.World, st world.Store) {
	if w != s.w {
		return
	}
	h := &s.hall
	tr := world.Write[world.Transform](ctx, st)
	feet := tr.Get(s.keeper).Position
	if s.frame.Command == Drop && !s.frame.Interact && h.Carrying {
		if p, room, ok := s.placeFuse(feet); ok {
			h.FuseRoom = room
			h.Dropped = p
			h.Carrying = false
		}
	}
	if s.frame.Interact {
		if i := s.boardAt(feet); i >= 0 {
			h.Gallery.Dial[i] = (h.Gallery.Dial[i] + 1) % 4
		}
		h.interactFuse(s.target(feet))
	}
	s.storeTick(feet)
	s.valvesTick(feet)
	if e, ok := st.Lookup(s.mapGate.ID); ok {
		s.mapGateTick(feet)
		tr.Get(e).Position = s.MapDoor()
	}
	if e, ok := st.Lookup(s.north.ID); ok {
		tr.Get(e).Position = s.NorthDoor()
	}
	for i, b := range s.seals {
		if e, ok := st.Lookup(b.ID); ok {
			tr.Get(e).Position = s.SealPosition(i)
		}
	}
	s.pull = s.frame.Interact && s.canPull(feet)
	sp, _ := physics.SpaceOf(w)
	for _, ev := range sp.Events() {
		if ev.Trigger == uuid.MustParse(plateID) && ev.Other == st.ID(s.keeper) {
			h.OnPlate = ev.Phase != physics.TriggerExit
		}
	}
	// Test the whole doorway, including the far side, before closing.
	s.occupied = math.Abs(float64(feet[2]-s.doorOrigin[2])) < .46 && math.Abs(float64(feet[0]-s.doorOrigin[0])) < 1.36
	s.depotTick(st, tr, feet)
	s.yardTick(feet)
	s.driver.Tick(s.scripts, ctx.Time().Tick)
	// The gate keeps time while the gallery is unloaded: the patroller's
	// route and the hub's sound go through it.
	if s.gate.IsGalleryGate() {
		if h.Pumps {
			h.Gallery.Gate = min(60, h.Gallery.Gate+1)
		} else {
			h.Gallery.Gate = max(0, h.Gallery.Gate-1)
		}
	}
	if gate, ok := st.Lookup(s.gate.ID); ok {
		tr.Get(gate).Position = s.GalleryDoor()
	}
	door, ok := st.Lookup(uuid.MustParse(doorID))
	if ok {
		tr.Get(door).Position = s.DoorPosition()
	}
}

// The hall's checkpoint already stores the carrier and pump state.
// Project them into the rules each tick so dropping the fuse or restoring
// a checkpoint cannot leave a second inventory out of sync.
func (h *Hall) interactFuse(target Target) {
	const fuse, pumps objective.Mask = 1, 1
	const (
		seek uint16 = iota
		deliver
		complete
	)
	var state objective.State
	if h.Pumps {
		state = objective.State{Stage: complete, Spent: fuse, Active: pumps}
	} else if h.Carrying {
		state = objective.State{Stage: deliver, Held: fuse}
	}
	var rule objective.Rule
	switch target {
	case Fuse:
		rule = objective.Rule{From: seek, To: deliver, Take: fuse}
	case Socket:
		rule = objective.Rule{From: deliver, To: complete, Consume: fuse, Activate: pumps}
	default:
		return
	}
	next, applied := state.Resolve(rule)
	if applied < 0 {
		return
	}
	h.Carrying = next.Held&fuse != 0
	h.Pumps = next.Active&pumps != 0
	h.Dropped = mgl32.Vec3{}
	h.FuseRoom = uuid.UUID{}
	if h.Pumps {
		h.FuseRoom = uuid.MustParse(pumpsGUID)
	}
}

// Target is an available interaction with the fuse or water sample.
type Target uint8

const (
	NoTarget Target = iota
	Fuse
	Socket
	Sample
	Analyser
	Shelf // returning a carried bottle to its place
)

func FusePosition() mgl32.Vec3   { return mgl32.Vec3{-1.2, -3.14, -23.6} }
func SocketPosition() mgl32.Vec3 { return mgl32.Vec3{0, -3.35, -32.68} }

// FuseResident gates both interaction and drawing while the owning room is absent.
func (s *Session) FuseResident() bool {
	return s.SluiceActive() || s.hall.FuseRoom != s.sluice.guid
}
func (s *Session) Target() Target { return s.target(s.Position()) }
func (s *Session) target(feet mgl32.Vec3) Target {
	if s.hall.Pumps {
		return s.storeTarget(feet)
	}
	if !s.FuseResident() {
		return NoTarget
	}
	if s.hall.Carrying {
		if feet.Add(mgl32.Vec3{0, 1.15, 0}).Sub(SocketPosition()).Len() <= 1.6 {
			return Socket
		}
	} else if s.hall.Dropped != (mgl32.Vec3{}) {
		if feet.Sub(s.hall.Dropped).Len() <= 1.2 {
			return Fuse
		}
	} else if feet[1] > -3.45 && feet.Sub(FusePosition()).Len() <= 1.1 {
		return Fuse
	}
	return NoTarget
}

// restartDoors only recreates flow. Every mutable counter is in Hall,
// including the remaining close delay. No coroutine keeps a world view.
func (s *Session) restartDoors() {
	if s.scripts != nil {
		s.driver.Stop(s.scripts)
	}
	s.scripts = script.New(func(id uuid.UUID) bool { _, ok := s.objects().Lookup(id); return ok })
	s.scripts.Monitor = s.monitor
	s.scripts.Start(uuid.MustParse(breakerID), "entry.breaker", s.breaker)
	s.scripts.Start(uuid.MustParse(doorID), "entry.door", s.slide)
	s.startBoards()
	s.replanForeman()
	s.startTenders()
}

func (s *Session) breaker(c *script.Ctx) {
	h := &s.hall
	for h.Lever == 0 && !s.pull {
		c.WaitTicks(1)
	}
	// The lever pose and power marker share a clip. Reconstruct its clock
	// from the checkpointed pose without replaying an earlier marker.
	const powerOn = 1
	clip := []anim.Clip{{Name: "pull_lever", Duration: 40, Events: []anim.Marker{{Tick: 22, ID: powerOn}}}}
	clock := anim.Clock{Started: h.Lever > 0, Time: uint64(h.Lever) * anim.One}
	for h.Lever < int(clip[0].Duration) {
		clock.Advance(clip, 0, uint32(anim.One), func(id uint16) {
			if id == powerOn {
				h.Powered = true
			}
		})
		h.Lever = int(clock.Time / anim.One)
		c.WaitTicks(1)
	}
}

func (s *Session) slide(c *script.Ctx) {
	h := &s.hall
	for !h.Powered {
		c.WaitTicks(1)
	}
	for {
		switch {
		case s.sluice != nil && s.sluice.phase != loadActive:
			h.Door, h.Delay = 0, 0
		case h.OnPlate || s.occupied:
			h.Delay = 180
			h.Door = min(60, h.Door+1)
		case h.Delay > 0:
			h.Delay--
		default:
			h.Door = max(0, h.Door-1)
		}
		c.WaitTicks(1)
	}
}
