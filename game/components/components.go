// Package components declares the reference game's own components, in the
// game's component namespace (blueprint §7): IDs from 1,000,000, issued by
// game/schema.lock, disjoint from the engine's schema.lock. They use the
// version 2 schema value kinds the rooms need: lists, enums, flags, typed
// references and linear colours.
//
// Every host registers them: the simulation session (so replays carry
// them in their schema hash), the game's presentation app, the editor and
// the scene formatter. Use [Register] for an app and [AddTypes] for a
// standalone world.Types.
package components

import (
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/world"
)

//go:generate go run github.com/trogonengine/trogon/core/tools/schemagen -lock ../schema.lock -first 1000000

// doorSides names the sides a door may swing toward, as flag bits.
const doorSides = "front|back"

// PatrolRoute is the ordered stops an NPC walks, such as room 3's tender.
//
//god3:component name=game.patrol_route id=1000000 version=1
type PatrolRoute struct {
	// Stops are the waypoints in walking order, in world space.
	Stops core.Array `god3:"id=1,name=stops,class=authored,element=vec3,items=32,unit=m"`
	// Wait is how long the NPC stands at each stop.
	Wait float32 `god3:"id=2,name=wait,class=authored,min=0,max=60,unit=s"`
	// Loop walks back to the first stop after the last.
	Loop bool `god3:"id=3,name=loop,class=authored"`
	// Next is the index of the stop being walked to.
	Next uint8 `god3:"id=4,name=next,class=runtime,max=31"`
}

// DoorState is a door's state, in the order of the enum names.
type DoorState uint8

// The door states.
const (
	DoorClosed DoorState = iota
	DoorOpening
	DoorOpen
	DoorClosing
)

// Door is a door with a switch.
//
//god3:component name=game.door id=1000001 version=1
type Door struct {
	// State is the door's state; the authored value is its state at load.
	State DoorState `god3:"id=1,name=state,class=authored,enum=closed|opening|open|closing"`
	// Swing is the sides the door may open toward.
	Swing uint8 `god3:"id=2,name=swing,class=authored,flags=@doorSides"`
	// Switch is the entity whose activation opens the door.
	Switch uuid.UUID `god3:"id=3,name=switch,class=authored,ref=entity"`
	// Mesh is the door leaf's mesh.
	Mesh uuid.UUID `god3:"id=4,name=mesh,class=authored,ref=asset:mesh"`
}

// Pump is a pump whose material slots and lamp the puzzle drives.
//
//god3:component name=game.pump id=1000002 version=1
type Pump struct {
	// Materials are the pump body's material slots, in mesh primitive order.
	Materials core.Array `god3:"id=1,name=materials,class=authored,element=uuid,items=8,ref=asset:material"`
	// Lamp is the running lamp's linear RGB radiance.
	Lamp mgl32.Vec3 `god3:"id=2,name=lamp,class=authored,min=0,colour"`
	// Rate is the flow rate the pump delivers when running.
	Rate float64 `god3:"id=3,name=rate,class=authored,min=0,unit=m3/s"`
}

// BayList is a room's storage bays, such as room 7's racks.
//
//god3:component name=game.bay_list id=1000003 version=1
type BayList struct {
	// Bays are the bay entities in shelf order.
	Bays core.Array `god3:"id=1,name=bays,class=authored,element=uuid,items=16,ref=entity"`
	// Labels are the bay signs, one per bay.
	Labels core.Array `god3:"id=2,name=labels,class=authored,element=text,items=16"`
	// Tints are the bay lights' linear RGBA colours.
	Tints core.Array `god3:"id=3,name=tints,class=authored,element=vec4,items=16,min=0,colour"`
	// Doors are the state of each bay door at load.
	Doors core.Array `god3:"id=4,name=doors,class=authored,element=uint,items=16,enum=closed|opening|open|closing"`
}

// Register adds the game's components to an app with the world plugin,
// as one atomic batch in the game namespace.
func Register(a *core.App) error {
	return world.RegisterGame(a, FirstComponentID, Types()...)
}

// AddTypes adds the game's component types to a standalone type set, such
// as one that parses scene files outside an app.
func AddTypes(t *world.Types) error {
	for _, ct := range Types() {
		if err := t.Add(ct); err != nil {
			return err
		}
	}
	return nil
}

// Types returns the game's component types in ID order.
func Types() []world.ComponentType {
	return []world.ComponentType{
		world.Define(PatrolRoute{Wait: 2, Loop: true}),
		world.Define(Door{}),
		world.Define(Pump{Rate: 1}),
		world.Define(BayList{}),
	}
}
