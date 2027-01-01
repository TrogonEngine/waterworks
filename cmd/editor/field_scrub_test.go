package main

import (
	"bytes"
	"testing"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/core/contracts/ui"
	"github.com/trogonengine/trogon/core/contracts/world"
)

func TestInspectorSchemaScrub(t *testing.T) {
	e, _ := newTestEditor(t)
	e.selectRow(0, false, false)
	e.selectRow(1, true, false)
	e.openFields()
	p := e.fields
	if len(p.ids) != 2 || !p.rows[0].Mixed {
		t.Fatal("expected mixed positions")
	}
	pos := func(i int) vec {
		st, _ := world.StoreOf(e.doc.World())
		ent, _ := st.Lookup(p.ids[i])
		return st.Get(ent, world.TransformComponentID).(*world.Transform).Position
	}
	before := [2]vec{pos(0), pos(1)}
	snapshot, err := e.doc.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	bounds := e.fields.packet(e.width, e.height).Bounds(e.width, e.height)
	mouse := func(kind core.InputKind, dx int) {
		e.handle(core.InputEvent{Kind: kind, Device: core.DeviceMouse}, false, float32(bounds.Min.X+32+dx), float32(bounds.Min.Y+ui.FieldTop+8))
	}
	mouse(core.InputPress, 0)
	for i := range 101 {
		mouse(core.InputPointer, i)
	}
	if e.doc.Dirty() || p.packet(e.width, e.height).Rows[0].Value != "Mixed  1.00" {
		t.Fatal("preview", e.status, p.message)
	}
	e.shortcut(key(platform.KeyEscape))
	mouse(core.InputRelease, 100)
	if e.doc.Dirty() || e.fields != p {
		t.Fatal("cancel")
	}
	mouse(core.InputPress, 0)
	for i := range 100 {
		mouse(core.InputPointer, i+1)
	}
	if e.doc.Revision() != 0 {
		t.Fatal("committed during scrub")
	}
	mouse(core.InputRelease, 100)
	if e.fields != nil || e.doc.Revision() != 1 {
		t.Fatal(e.status, p.message)
	}
	for i, v := range before {
		if got := pos(i); got != v.Add(vec{1, 0, 0}) {
			t.Fatal(i, got, v)
		}
	}
	e.shortcut(ctrl(platform.KeyZ))
	after, err := e.doc.Snapshot()
	if err != nil || !bytes.Equal(after, snapshot) {
		t.Fatal("undo", err)
	}
	e.openFields()
	mouse(core.InputPress, 0)
	mouse(core.InputRelease, 1)
	if e.fields.history == nil {
		t.Fatal("click should edit")
	}
	e.shortcut(key(platform.KeyEscape))
	mouse(core.InputPress, 0)
	mouse(core.InputPointer, 50)
	e.handle(core.InputEvent{Kind: core.InputFocus}, false, 0, 0)
	mouse(core.InputRelease, 50)
	if e.fields != nil || e.doc.Dirty() {
		t.Fatal("focus loss")
	}
}
