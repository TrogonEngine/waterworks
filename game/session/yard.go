package session

import (
	"context"
	"errors"
	"fmt"
	"math"
	"runtime"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"uuid"

	"github.com/trogonengine/trogon/assets"
	"github.com/trogonengine/trogon/core"
	contract "github.com/trogonengine/trogon/core/contracts/assets"
	"github.com/trogonengine/trogon/core/contracts/physics"
	"github.com/trogonengine/waterworks/game/objective"
	"github.com/trogonengine/waterworks/game/rooms"
)

// Room 8, the reservoir yard (blueprint §16.4): the Keeper fits the crank
// to the sluice wheel and holds it for WheelHold ticks; the water then
// rises from the basin's floor to RiseTop over RiseTicks, and the credits
// are requested CreditsAt ticks after the wheel turned.
const (
	yardGUID  = "da24d4bd-0e14-5d8c-8661-d641ec22c1b7"
	WheelHold = 180
	RiseTicks = 1200
	CreditsAt = 1380
	RiseFrom  = rooms.BasinFloor
	RiseTop   = -.5
)

// yardGroundID is the ground's collider entity.
const yardGroundID = "3f1c9a5e-7d24-5b8e-9c61-2e4a8b0d6f17"

// Yard is room 8's saved state. Finale counts ticks from the wheel
// turning, from 1.
type Yard struct {
	Hold, Finale int
}

// Turned reports whether the wheel has been turned.
func (y Yard) Turned() bool { return y.Finale > 0 }

// Water returns the water's height in the basin.
func (y Yard) Water() float32 {
	if y.Finale == 0 {
		return RiseFrom
	}
	t := min(float32(y.Finale-1)/RiseTicks, 1)
	return RiseFrom + float32((RiseTop-RiseFrom)*t)
}

// Full reports whether the water has finished rising.
func (y Yard) Full() bool { return y.Finale > RiseTicks }

// Credits reports whether the credits have been requested.
func (y Yard) Credits() bool { return y.Finale > CreditsAt }

func (y *Yard) hash(h *core.StateHasher) {
	h.Int64(int64(y.Hold))
	h.Int64(int64(y.Finale))
}

// yardRuntime holds what the yard needs beyond its saved state: the
// registry that serves its ground mesh to the collision simulation.
type yardRuntime struct {
	loaded bool
	source *assets.MemSource
	plugin *assets.Plugin
	scope  contract.ScopeID
	ground contract.Handle
	seized bool // a test fault: the wheel never turns
}

// yardAssets is the plugin serving the ground mesh. It must be built
// into the app before the collision plugin's Init.
func (s *Session) yardAssets() (*assets.Plugin, error) {
	src := assets.NewMemSource()
	if err := src.Put(rooms.YardAssets()[0]); err != nil {
		return nil, err
	}
	s.yard.source = src
	s.yard.plugin = assets.NewPlugin(assets.Config{Source: src})
	return s.yard.plugin, nil
}

// initYard loads the ground mesh before the first tick, so every run sees
// the same ground from tick 0, and spawns its mesh collider.
func (s *Session) initYard(blocks []Block) error {
	found := false
	for _, b := range blocks {
		found = found || b.Room == uuid.MustParse(yardGUID)
	}
	if !found {
		return nil
	}
	reg, ok := s.app.Resource[contract.Registry]()
	if !ok {
		return errors.New("yard: no asset registry")
	}
	scope, err := reg.NewScope("waterworks.yard")
	if err != nil {
		return err
	}
	g := contract.GUID(uuid.MustParse(rooms.YardGroundGUID))
	h, err := reg.Request(scope, g, contract.KindMesh)
	if err != nil {
		return err
	}
	s.yard.scope, s.yard.ground = scope, h
	// The source decodes on a loader task. Join that load, then apply its
	// completion to the slot on this goroutine.
	if l, ok := reg.(interface {
		Load(context.Context, contract.GUID) (contract.Asset, error)
	}); ok {
		if _, err := l.Load(context.Background(), g); err != nil {
			return fmt.Errorf("yard: ground mesh: %w", err)
		}
	}
	for wait := 0; reg.Status(h).State == contract.StatePending; wait++ {
		if wait == 1<<20 {
			return errors.New("yard: ground mesh did not load")
		}
		if r, ok := reg.(interface{ Apply(time.Duration) int }); ok {
			r.Apply(0)
		}
		runtime.Gosched()
	}
	if reg.Status(h).State != contract.StateReady {
		return errors.New("yard: ground mesh failed to load")
	}
	e, err := s.spawn(uuid.MustParse(yardGroundID), mgl32.Vec3{})
	if err != nil {
		return err
	}
	raw, err := s.objects().Add(e, physics.ColliderComponentID)
	if err != nil {
		return err
	}
	c := raw.(*physics.Collider)
	c.Shape, c.Mesh, c.HalfExtents = physics.ShapeMesh, uuid.MustParse(rooms.YardGroundGUID), mgl32.Vec3{1, 1, 1}
	s.yard.loaded = true
	return nil
}

// YardLoaded reports whether the level has the yard.
func (s *Session) YardLoaded() bool { return s.yard.loaded }

// InYard reports membership by the authored scene GUID.
func (b Block) InYard() bool { return b.Room == uuid.MustParse(yardGUID) }

// YardVisible reports whether the yard can be seen from feet: from the
// yard itself, the entry hall, and room 2, whose stairs and landing look
// up through the hall's north door.
func YardVisible(feet mgl32.Vec3) bool {
	return InYard(feet) || feet[2] > -24.3 && feet[0] > -4.2 && feet[0] < 4.2
}

// InYard reports whether feet stand in the yard, south of the hall.
func InYard(feet mgl32.Vec3) bool { return feet[2] > rooms.YardMinZ }

// AtWheel reports whether the Keeper can turn the wheel: at its stand,
// facing it, with the crank.
func (s *Session) AtWheel() bool { return s.atWheel(s.Position()) }
func (s *Session) atWheel(feet mgl32.Vec3) bool {
	if !s.yard.loaded || s.yard.seized || !s.hall.Depot.Crank || s.hall.Yard.Turned() {
		return false
	}
	d := rooms.WheelPosition().Sub(feet)
	d[1] = 0
	if d.Len() > 1.4 {
		return false
	}
	sn, cs := math.Sincos(float64(s.yaw))
	return float64(float64(d[0])*sn)-float64(float64(d[2])*cs) > .7*float64(d.Len())
}

// yardTick runs in the mechanisms system.
func (s *Session) yardTick(feet mgl32.Vec3) {
	if !s.yard.loaded {
		return
	}
	y := &s.hall.Yard
	if y.Turned() {
		y.Finale++
	} else {
		var finished bool
		y.Hold, finished = objective.Hold(y.Hold, WheelHold, s.atWheel(feet), s.frame.Hold)
		if finished {
			y.Finale = 1
		}
	}
}

// YardWater returns the basin's water height.
func (s *Session) YardWater() float32 { return s.hall.Yard.Water() }
