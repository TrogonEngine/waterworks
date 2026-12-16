package session_test

import (
	"testing"

	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
)

func TestHoldToggleForHeldInteractions(t *testing.T) {
	on := settings.Access{ToggleRun: true, ToggleInteract: true}
	type step struct {
		run, hold, moving, atHold bool
		command                   session.Command
		wantRun, wantHold         bool
	}
	play := func(name string, a settings.Access, steps []step) {
		var l session.Latch
		for i, s := range steps {
			f := session.Frame{Run: s.run, Hold: s.hold, Command: s.command}
			if s.moving {
				f.Forward = 1
			}
			l.Apply(&f, a, s.atHold)
			if s.command == session.None && (f.Run != s.wantRun || f.Hold != s.wantHold) {
				t.Errorf("%s step %d: run %v hold %v, want %v %v", name, i, f.Run, f.Hold, s.wantRun, s.wantHold)
			}
		}
	}
	play("off", settings.Access{}, []step{
		{run: true, hold: true, atHold: true, wantRun: true, wantHold: true},
		{atHold: true},
	})
	play("hold", on, []step{
		{hold: true, atHold: true, wantHold: true},
		{atHold: true, wantHold: true},             // released, still holding
		{hold: true, atHold: true},                 // pressed again: lets go
		{atHold: true},                             //
		{hold: true, atHold: true, wantHold: true}, //
		{},                         // walked away, or the lever is thrown
		{atHold: true},             // coming back does not resume
		{hold: true},               // a press elsewhere
		{hold: true, atHold: true}, // carried to the lever is not a press
	})
	play("run", on, []step{
		{run: true, moving: true, wantRun: true},
		{moving: true, wantRun: true},
		{}, // standing still ends it
		{moving: true},
		{run: true, moving: true, wantRun: true},
		{command: session.Pause},
		{moving: true},
	})
}
