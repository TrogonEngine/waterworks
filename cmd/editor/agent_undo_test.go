package main

import (
	"testing"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/trogon/editor/document"
)

// TestEditorHumanUndoSkipsAgent is the M5 exit gate against the live
// editor: the human's Ctrl+Z and Ctrl+Y walk the human's own edits and
// never take back an agent's batch, which history.undo still can.
func TestEditorHumanUndoSkipsAgent(t *testing.T) {
	e, _ := newTestEditor(t)
	d := e.doc
	press := func(key uint16, ctrl bool) {
		t.Helper()
		e.handle(core.InputEvent{Device: core.DeviceKeyboard, Code: key}, ctrl, 0, 0)
	}
	e.selected = 1
	e.pick(593, 470)
	crate := e.rows[e.selected].id
	press(platform.KeyRight, false)
	if e.position()[0] != -1.4 {
		t.Fatal("human move", e.status, e.position())
	}

	// An agent moves another entity after the human's edit.
	other := e.rows[0].id
	if other == crate {
		other = e.rows[2].id
	}
	st, _ := world.StoreOf(d.World())
	at := func(id [16]byte) float32 {
		obj, _ := st.Lookup(id)
		return st.Get(obj, world.TransformComponentID).(*world.Transform).Position[1]
	}
	before := at(other)
	res, err := d.ApplyBatch(document.Batch{AgentID: "a", IdempotencyKey: "lift", SessionID: 1, Label: "lift",
		Commands: []core.Command{core.SetField(other, world.TransformComponentID, 1, core.Vec3Value(func() [3]float32 {
			obj, _ := st.Lookup(other)
			p := st.Get(obj, world.TransformComponentID).(*world.Transform).Position
			return [3]float32{p[0], p[1] + 3, p[2]}
		}()))}})
	if err != nil {
		t.Fatal(err)
	}

	press(platform.KeyZ, true)
	if e.position()[0] != -1.5 || at(other) != before+3 {
		t.Fatal("Ctrl+Z", e.status, e.position(), at(other))
	}
	press(platform.KeyZ, true)
	if at(other) != before+3 {
		t.Fatal("a second Ctrl+Z took back the agent's batch", e.status)
	}
	press(platform.KeyY, true)
	if e.position()[0] != -1.4 || at(other) != before+3 {
		t.Fatal("Ctrl+Y", e.status, e.position(), at(other))
	}

	// history.undo still takes back the agent's own batch.
	if err := d.UndoBatch(res.Revision, "a"); err != nil {
		t.Fatal(err)
	}
	if at(other) != before || e.position()[0] != -1.4 {
		t.Fatal("history.undo", at(other), e.position())
	}
}
