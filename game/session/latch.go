package session

import "github.com/trogonengine/waterworks/game/settings"

// Latch turns held actions into toggles for players who cannot hold a
// button. It edits a frame before the frame is recorded, so replays and
// saves never depend on the setting. The zero value is released.
type Latch struct {
	run, interact     bool
	runDown, holdDown bool
}

// Apply updates the toggles from f's physical state and rewrites f.
// atHold reports that the Keeper faces something to hold; leaving it, or
// finishing the hold, releases the toggle.
func (l *Latch) Apply(f *Frame, a settings.Access, atHold bool) {
	if f.Command == Pause || f.Command == Resume {
		*l = Latch{}
		return
	}
	run, hold := f.Run, f.Hold
	if a.ToggleRun {
		if run && !l.runDown {
			l.run = !l.run
		}
		// Standing still ends the run, as letting go of the key would.
		if f.Right == 0 && f.Forward == 0 && !run {
			l.run = false
		}
		f.Run = l.run
	} else {
		l.run = false
	}
	if a.ToggleInteract {
		if hold && !l.holdDown {
			l.interact = atHold && !l.interact
		}
		l.interact = l.interact && atHold
		f.Hold = l.interact
	} else {
		l.interact = false
	}
	l.runDown, l.holdDown = run, hold
}
