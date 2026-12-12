package main

import (
	"testing"

	"github.com/trogonengine/trogon/contracts/platform"
	"github.com/trogonengine/trogon/contracts/ui"
	"github.com/trogonengine/trogon/contracts/world"
	"github.com/trogonengine/trogon/core"
)

func fieldMouse(e *editor, axis int, kind core.InputKind, dx float32) {
	_, right, _ := e.dock.Sizes(e.width, e.height)
	e.handle(core.InputEvent{Kind: kind, Device: core.DeviceMouse}, false, float32(e.width-right+90)+dx, float32(ui.NumberTop+axis*ui.NumberStride+12))
}
func fieldClick(e *editor, axis int) {
	fieldMouse(e, axis, core.InputPress, 0)
	fieldMouse(e, axis, core.InputRelease, 0)
}

func TestInspectorDragIsOneStep(t *testing.T) {
	e, _ := newTestEditor(t)
	start := e.position()
	fieldMouse(e, 0, core.InputPress, 0)
	for i := range 51 {
		fieldMouse(e, 0, core.InputPointer, float32(i))
	}
	if e.doc.Dirty() || e.number == nil || e.packet().NumberText != "0.500 delta" {
		t.Fatal("preview changed document")
	}
	fieldMouse(e, 0, core.InputRelease, 50)
	if e.position() != start.Add(vec{.5, 0, 0}) || e.doc.Revision() != 1 {
		t.Fatal(e.position(), e.status)
	}
	e.shortcut(ctrl(platform.KeyZ))
	if e.position() != start || e.doc.Dirty() {
		t.Fatal("undo")
	}
	fieldMouse(e, 2, core.InputPress, 0)
	fieldMouse(e, 2, core.InputPointer, 50)
	e.shortcut(key(platform.KeyEscape))
	fieldMouse(e, 2, core.InputRelease, 50)
	if e.position() != start || e.doc.Dirty() {
		t.Fatal("cancel")
	}
}

func TestInspectorMixedValues(t *testing.T) {
	e, _ := newTestEditor(t)
	e.selectRow(0, false, false)
	e.selectRow(1, true, false)
	if !e.packet().Mixed[0] {
		t.Fatal("missing mixed value")
	}
	st, _ := world.StoreOf(e.doc.World())
	positions := func() (out [2]world.Transform) {
		for i := range out {
			ent, _ := st.Lookup(e.rows[i].id)
			out[i] = *st.Get(ent, world.TransformComponentID).(*world.Transform)
		}
		return
	}
	start := positions()
	fieldClick(e, 0)
	for _, k := range []uint16{platform.Key2, platform.KeyComma, platform.Key5, platform.KeyNumpadMultiply, platform.Key3, platform.KeyEnter} {
		e.shortcut(key(k))
	}
	want := start
	for i := range want {
		want[i].Position[0] = 7.5
	}
	if e.packet().Mixed[0] || positions() != want || e.doc.Revision() != 1 {
		t.Fatal(positions(), e.status)
	}
	e.shortcut(ctrl(platform.KeyZ))
	if positions() != start || e.doc.Dirty() {
		t.Fatal("mixed undo")
	}
}

func TestInspectorFieldUndo(t *testing.T) {
	e, _ := newTestEditor(t)
	e.shortcut(key(platform.KeyRight))
	before := e.position()
	fieldClick(e, 2)
	e.shortcut(key(platform.Key2))
	e.shortcut(key(platform.Key3))
	e.shortcut(ctrl(platform.KeyZ))
	if e.number == nil || e.number.text() != "2" || e.position() != before || e.doc.Revision() != 1 {
		t.Fatal("editor handled field undo")
	}
	e.shortcut(key(platform.KeySlash))
	e.shortcut(key(platform.Key0))
	e.shortcut(key(platform.KeyEnter))
	if e.number == nil || e.doc.Revision() != 1 {
		t.Fatal("accepted division by zero")
	}
	e.shortcut(key(platform.KeyDelete))
	e.shortcut(key(platform.KeyEnter))
	if e.position() != before || e.doc.Revision() != 1 {
		t.Fatal("empty committed")
	}
}

func TestInspectorRotationScale(t *testing.T) {
	e, _ := newTestEditor(t)
	e.selectRow(0, false, false)
	snapshot := func() string {
		data, err := e.doc.Snapshot()
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	initial := snapshot()
	e.shortcut(key(platform.KeyE))
	typeField := func(axis int, keys ...uint16) {
		fieldClick(e, axis)
		for _, k := range keys {
			e.shortcut(key(k))
		}
		e.shortcut(key(platform.KeyEnter))
	}
	typeField(0)
	if snapshot() != initial || e.doc.Dirty() {
		t.Fatal("untouched rotation committed")
	}
	for axis, k := range []uint16{platform.Key2, platform.Key3, platform.Key4} {
		typeField(axis, k, platform.Key0)
	}
	if p := e.packet(); vec(p.XYZ).Sub(vec{20, 30, 40}).Len() > .001 || p.TransformLabel != "LOCAL ROTATION    /    deg" {
		t.Fatal(p.XYZ, p.TransformLabel, e.status)
	}
	before := snapshot()
	e.selectRow(1, true, false)
	if !e.packet().Mixed[0] {
		t.Fatal("missing mixed rotation")
	}
	rev := e.doc.Revision()
	fieldMouse(e, 0, core.InputPress, 0)
	fieldMouse(e, 0, core.InputPointer, 10)
	if snapshot() != before {
		t.Fatal("preview committed")
	}
	fieldMouse(e, 0, core.InputRelease, 10)
	if e.doc.Revision() != rev+1 || !e.packet().Mixed[0] {
		t.Fatal(e.status)
	}
	e.shortcut(ctrl(platform.KeyZ))
	if snapshot() != before {
		t.Fatal("rotation undo")
	}
	e.shortcut(key(platform.KeyR))
	typeField(2, platform.Key2, platform.KeyComma, platform.Key5)
	if p := e.packet(); p.TransformLabel != "LOCAL SCALE" || p.Mixed[2] || p.XYZ[2] != 2.5 {
		t.Fatal(p.XYZ, e.status)
	}
	after := snapshot()
	e.shortcut(ctrl(platform.KeyZ))
	if snapshot() != before {
		t.Fatal("scale undo")
	}
	e.shortcut(ctrl(platform.KeyY))
	if snapshot() != after {
		t.Fatal("scale redo")
	}
}
