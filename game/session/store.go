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
func (s *Session) SampleID() uuid.UUID {
	if s.inventory == nil {
		return uuid.UUID{}
	}
	return s.inventory.Bottles[6][2][46].ID
}
func (s *Session) NearSample() bool {
	if s.inventory == nil {
		return false
	}
	return s.nearSample(s.Position())
}
func (s *Session) nearSample(p mgl32.Vec3) bool {
	v := s.inventory.Bottles[6][2][46].Position
	return p[0] < v[0] && p[0] > v[0]-1.25 && absZ(p[2]-v[2]) < .45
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
		h.Carry = s.SampleID()
	case Analyser:
		h.Analysed = true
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
	if h.Carry == (uuid.UUID{}) && s.nearSample(p) {
		return Sample
	}
	if h.Carry == s.SampleID() && p.Add(mgl32.Vec3{0, 1.25, 0}).Sub(AnalyserPosition()).Len() < 1.5 {
		return Analyser
	}
	return NoTarget
}
