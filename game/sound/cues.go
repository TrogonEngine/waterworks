package sound

import (
	"uuid"

	"github.com/trogonengine/waterworks/game/session"
)

// Cues describes the informational sounds of one completed tick. Click
// names the mechanism for localization. A failed valve sequence can make
// both sounds at once, in which case the reset takes the caption slot.
type Cues struct {
	Click string
	Hiss  bool
	// Glass marks a bottle being taken, put back or handed over: it plays
	// a glass clink in place of the mechanical click.
	Glass bool
}

// Changes is independent of the mixer, so captions work when muted or
// running without an output device. Ambient loops and the player's own
// footsteps convey no puzzle state. Starting the pumps does.
func Changes(last, h session.Hall) Cues {
	c := Cues{Hiss: h.Valves.Reset > last.Valves.Reset}
	switch {
	case last.Valves.Progress != h.Valves.Progress:
		c.Click = "hud.valveClick"
		if h.Valves.Progress == 3 {
			c.Click = "hud.gateOpen"
		}
	case last.Carrying != h.Carrying:
		switch {
		case h.Pumps && !last.Pumps:
			c.Click = "hud.pumpsStart"
		case h.Carrying:
			c.Click = "hud.fuseTaken"
		default:
			c.Click = "hud.fuseDropped"
		}
	case last.Store.Carry != h.Store.Carry:
		c.Glass = true
		switch {
		case h.Store.Analysed:
			c.Click = "hud.sampleAnalysed"
		case h.Store.Spent != last.Store.Spent:
			c.Click = "hud.sampleRejected"
		case h.Store.Carry == (uuid.UUID{}):
			c.Click = "hud.sampleReturned"
		default:
			c.Click = "hud.sampleTaken"
		}
	case last.Powered != h.Powered:
		c.Click = "hud.breakerClick"
	case last.OnPlate != h.OnPlate:
		c.Click = "hud.plateUp"
		if h.OnPlate {
			c.Click = "hud.plateDown"
		}
	case last.Gallery.Dial != h.Gallery.Dial || last.Gallery.Columns != h.Gallery.Columns:
		c.Click = "hud.relays"
		if h.Gallery.Solved() {
			c.Click = "hud.galleryOpen"
		} else if last.Gallery.Dial != h.Gallery.Dial {
			c.Click = "hud.switchClick"
		} else {
			// A board out of sight finishing its chase is still news.
			for i, n := range h.Gallery.Columns {
				if n == 8 && last.Gallery.Columns[i] < 8 {
					c.Click = "hud.boardLit"
				}
			}
		}
	case last.Store.Doors != h.Store.Doors:
		// The airlock's seals: only the start of travel and the closed stop.
		for i, n := range h.Store.Doors {
			switch was := last.Store.Doors[i]; {
			case was == 0 && n > 0:
				c.Click = "hud.sealOpens"
			case was > 0 && n == 0:
				c.Click = "hud.sealShut"
			}
		}
	case last.Depot.Thrown() != h.Depot.Thrown():
		c.Click = "hud.depotSwitch"
	case last.Depot.Crank != h.Depot.Crank:
		c.Click = "hud.crankTaken"
	case last.Yard.Turned() != h.Yard.Turned():
		c.Click = "hud.waterRises"
	case last.Yard.Full() != h.Yard.Full():
		c.Click = "hud.waterFull"
	case last.Depot.Wave != h.Depot.Wave && last.Depot.Awake() < session.DepotTenders && h.Depot.Awake() == session.DepotTenders:
		c.Click = "hud.tendersAwake"
	}
	return c
}

func (c Cues) Caption() string {
	if c.Hiss {
		return "hud.reset"
	}
	return c.Click
}
