//god3:sim

package session

import (
	"fmt"
	"uuid"
)

// Progress is the persistent part of a campaign. The Keeper starts at the
// entrance with a fresh clock, scripts, room loader and physics world. Items
// are identified by authored IDs, never by display name or runtime handle.
type Progress struct {
	Powered  bool         `json:"powered"`
	Fuse     bool         `json:"holding_fuse"`
	Pumps    bool         `json:"pumps"`
	Valves   int          `json:"valves"`
	Dials    [4]int       `json:"dials"`
	Bottle   uuid.UUID    `json:"bottle"`
	Consumed [6]uuid.UUID `json:"consumed"`
	Switch   bool         `json:"switch"`
	Crank    bool         `json:"crank"`
	Wheel    bool         `json:"wheel"`
}

// Progress returns a value with no references into the live simulation.
// A dropped fuse returns to its shelf on a fresh start.
func (s *Session) Progress() Progress {
	h := &s.hall
	p := Progress{Powered: h.Powered, Fuse: h.Carrying, Pumps: h.Pumps, Valves: h.Valves.Progress,
		Dials: h.Gallery.Dial, Bottle: h.Store.Carry, Switch: h.Depot.Thrown(), Crank: h.Depot.Crank, Wheel: h.Yard.Turned()}
	n := 0
	if h.Store.Analysed {
		p.Consumed[n] = s.SampleID()
		n++
	}
	for i := 1; i < len(Carriable()); i++ {
		if h.Store.Spent&(1<<(i-1)) != 0 {
			p.Consumed[n] = s.CarriableID(i)
			n++
		}
	}
	return p
}

// CheckProgress verifies the record against this level before offering Continue.
func (s *Session) CheckProgress(p Progress) error {
	_, err := s.progressStore(p)
	return err
}

func (s *Session) progressStore(p Progress) (StoreState, error) {
	var empty StoreState
	if (p.Fuse && p.Pumps) || ((p.Fuse || p.Pumps) && !p.Powered) ||
		p.Valves < 0 || p.Valves > 3 || (p.Valves != 0 && !p.Pumps) ||
		(p.Switch && (!s.DepotLoaded() || !p.Pumps)) || (p.Crank && !p.Switch) ||
		(p.Wheel && (!s.YardLoaded() || !p.Crank)) {
		return empty, fmt.Errorf("inconsistent campaign objectives")
	}
	for i, dial := range p.Dials {
		if dial < 0 || dial > 3 || (dial != 0 && (!p.Pumps || s.boards[i].ID == (uuid.UUID{}))) {
			return empty, fmt.Errorf("invalid gallery dial %d", i)
		}
	}
	var state StoreState
	var used [6]bool
	for i, id := range append(p.Consumed[:], p.Bottle) {
		if id == (uuid.UUID{}) {
			continue
		}
		slot := -1
		for j := range len(Carriable()) {
			if s.CarriableID(j) == id {
				slot = j
				break
			}
		}
		if !p.Pumps || slot < 0 || used[slot] {
			return empty, fmt.Errorf("unavailable or duplicate bottle %s", id)
		}
		used[slot] = true
		switch {
		case i == len(p.Consumed):
			if state.Analysed {
				return empty, fmt.Errorf("carrying a bottle after analysis")
			}
			state.Carry = id
		case slot == 0:
			state.Analysed = true
		default:
			state.Spent |= 1 << (slot - 1)
		}
	}
	return state, nil
}

// Continue applies a validated record to the fresh game at the main menu.
// Moving parts resume at settled poses without replaying rewards or sounds.
func (s *Session) Continue(p Progress) error {
	if s.SimulationTick() != 0 || s.Progress() != (Progress{}) || s.paused {
		return fmt.Errorf("continue requires a fresh campaign")
	}
	store, err := s.progressStore(p)
	if err != nil {
		return err
	}
	h := &s.hall
	h.Powered, h.Carrying, h.Pumps, h.Store = p.Powered, p.Fuse, p.Pumps, store
	if p.Powered {
		h.Lever = 40
	}
	if p.Fuse {
		h.FuseRoom = uuid.UUID{}
	}
	if p.Pumps {
		h.FuseRoom = uuid.MustParse(pumpsGUID)
		h.Gallery.Gate = 60
	}
	h.Valves.Progress = p.Valves
	if p.Valves == 3 {
		h.Valves.Gate = 60
	}
	h.Gallery.Dial = p.Dials
	for i, dial := range p.Dials {
		if dial == Pattern(i) {
			h.Gallery.Columns[i] = 8
		}
	}
	if h.Gallery.Solved() {
		h.MapGate = 60
	}
	if p.Switch {
		d := &h.Depot
		d.Wave = WakeStagger*(DepotTenders-1) + WakeTicks + 1
		for i := range d.Tenders {
			d.Tenders[i] = Tender{State: TenderAwake, Ticks: uint16(i * 37 % IdleTicks)}
		}
		if p.Crank {
			d.Crank = true
			d.Foreman.Give = GiveTicks
		}
	}
	if p.Wheel {
		h.Yard.Finale = CreditsAt + 1
	}
	return nil
}
