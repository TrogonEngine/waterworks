//god3:sim

package session

import (
	"github.com/go-gl/mathgl/mgl32"
	"uuid"

	"github.com/trogonengine/waterworks/game/rooms"
)

// StoreState survives checkpoints and presentation unloads. The carried
// bottle keeps its expanded prefab ID even with its rack absent.
type StoreState struct {
	Doors    [2]int
	ToStore  bool
	Carry    uuid.UUID
	Analysed bool
	// Spent has bit i set once the analyser has rejected decoy i+1 of
	// Carriable(). A rejected bottle stays with the analyser.
	Spent uint8
}

// Carriable is the sample from the tender's code (aisle 7, shelf 3, bottle
// 47) followed by its five decoys, as [aisle][shelf][bottle] indices:
// both neighbours six places along the same shelf, the same place one
// aisle west and in aisle 2, and the same height on the rack's east face.
// No two reach areas overlap.
func Carriable() [6][3]int {
	return [6][3]int{{6, 2, 46}, {6, 2, 40}, {6, 2, 52}, {5, 2, 46}, {1, 2, 46}, {6, 7, 46}}
}

func (b Block) Seal() int {
	switch b.ID {
	case uuid.MustParse("ec6b3581-f527-5edc-8c0e-c1e6560e500e"):
		return 0
	case uuid.MustParse("b1e28d47-75ac-5a7f-b581-d871e42ff546"):
		return 1
	}
	return -1
}
func (s *Session) SealPosition(i int) mgl32.Vec3 {
	p := s.seals[i].Center
	p[2] -= float32(float32(s.hall.Store.Doors[i]) * .05)
	return p
}

// Inventory is the immutable layout compiled before the session opens.
func (s *Session) Inventory() *rooms.Stock { return s.inventory }
func AnalyserPosition() mgl32.Vec3         { return mgl32.Vec3{6, -3.25, -32.57} }
func (s *Session) SampleID() uuid.UUID     { return s.CarriableID(0) }

// CarriableID is the ID of Carriable()[i], or zero before the store loads.
func (s *Session) CarriableID(i int) uuid.UUID {
	if s.inventory == nil {
		return uuid.UUID{}
	}
	a := Carriable()[i]
	return s.inventory.Bottles[a[0]][a[1]][a[2]].ID
}

// Carried is the index in Carriable() of the bottle in the Keeper's hand, or -1.
func (s *Session) Carried() int {
	h := &s.hall.Store
	for i := range len(Carriable()) {
		if h.Carry != (uuid.UUID{}) && h.Carry == s.CarriableID(i) {
			return i
		}
	}
	return -1
}

// Shelved reports whether Carriable()[i] stands in its place on the shelf.
func (s *Session) Shelved(i int) bool {
	h := &s.hall.Store
	if s.inventory == nil || h.Carry == s.CarriableID(i) {
		return false
	}
	if i == 0 {
		return !h.Analysed
	}
	return h.Spent&(1<<(i-1)) == 0
}

// Reachable is the index of the shelved carriable bottle the Keeper can
// take from where it stands with empty hands, or -1.
func (s *Session) Reachable() int {
	if s.inventory == nil || s.hall.Store.Carry != (uuid.UUID{}) || s.hall.Store.Analysed {
		return -1
	}
	return s.reachable(s.Position())
}
func (s *Session) reachable(p mgl32.Vec3) int {
	for i := range len(Carriable()) {
		if s.Shelved(i) && s.nearBottle(p, i) {
			return i
		}
	}
	return -1
}
func (s *Session) NearSample() bool {
	if s.inventory == nil {
		return false
	}
	return s.nearBottle(s.Position(), 0)
}

// nearBottle: standing in the aisle in front of the bottle's shelf face,
// within 1.25 m of it across the aisle and 0.45 m along it.
func (s *Session) nearBottle(p mgl32.Vec3, i int) bool {
	a := Carriable()[i]
	v := s.inventory.Bottles[a[0]][a[1]][a[2]].Position
	across := v[0] - p[0]
	if a[1] >= 5 {
		across = -across
	}
	return across > 0 && across < 1.25 && absZ(p[2]-v[2]) < .45
}
func absZ(x float32) float32 {
	if x < 0 {
		return -x
	}
	return x
}
func (s *Session) storeTick(p mgl32.Vec3) {
	if !s.hall.Pumps || s.inventory == nil {
		return
	}
	h := &s.hall.Store
	// Approach from either side. Crossing the centre changes the requested
	// door. The other leaf must have reached its closed stop first.
	wanted := -1
	if absZ(p[2]+27.1) < 1.25 && p[0] > 10.3 && p[0] < 17.65 {
		if p[0] <= 12.5 {
			h.ToStore = true
		} else if p[0] >= 15.7 {
			h.ToStore = false
		}
		wanted = 0
		if h.ToStore && p[0] >= 14.1 || !h.ToStore && p[0] > 14.1 {
			wanted = 1
		}
	}
	// Hold both seals closed for one complete tick before opening the next.
	canOpen := wanted >= 0 && h.Doors[1-wanted] == 0
	// Returning from the store, wait in the airlock until the adjacent
	// sluice has been restored. The player can still retreat into storage.
	if wanted == 0 && !h.ToStore && !s.SluiceActive() {
		canOpen = false
	}
	for i := range h.Doors {
		if wanted != i {
			h.Doors[i] = max(0, h.Doors[i]-1)
		}
	}
	if canOpen {
		h.Doors[wanted] = min(30, h.Doors[wanted]+1)
	}
	if !s.frame.Interact {
		return
	}
	switch s.storeTarget(p) {
	case Sample:
		h.Carry = s.CarriableID(s.reachable(p))
	case Shelf:
		h.Carry = uuid.UUID{}
	case Analyser:
		// The analyser keeps whatever it is given and accepts only the sample.
		if i := s.Carried(); i == 0 {
			h.Analysed = true
		} else {
			h.Spent |= 1 << (i - 1)
		}
		h.Carry = uuid.UUID{}
	}
}

// The shelf remains in the inventory layout after collection. Only show
// an interaction when the same input would actually change the store.
func (s *Session) storeTarget(p mgl32.Vec3) Target {
	h := &s.hall.Store
	if s.inventory == nil || h.Analysed {
		return NoTarget
	}
	if h.Carry == (uuid.UUID{}) {
		if s.reachable(p) >= 0 {
			return Sample
		}
		return NoTarget
	}
	i := s.Carried()
	if i >= 0 && p.Add(mgl32.Vec3{0, 1.25, 0}).Sub(AnalyserPosition()).Len() < 1.5 {
		return Analyser
	}
	// A bottle goes back only to its own place.
	if i >= 0 && s.nearBottle(p, i) {
		return Shelf
	}
	return NoTarget
}
