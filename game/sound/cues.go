package sound

import "github.com/trogonengine/waterworks/game/session"

// Cues describes the informational sounds of one completed tick. Click
// names the mechanism for localization. A failed valve sequence can make
// both sounds at once, in which case the reset takes the caption slot.
type Cues struct {
	Click string
	Hiss  bool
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
		c.Click = "hud.sampleTaken"
		if h.Store.Analysed {
			c.Click = "hud.sampleAnalysed"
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
		}
	}
	return c
}

func (c Cues) Caption() string {
	if c.Hiss {
		return "hud.reset"
	}
	return c.Click
}
