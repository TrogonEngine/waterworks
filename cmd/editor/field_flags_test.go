package main

import (
	"bytes"
	"testing"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/physics"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/core/contracts/ui"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/trogon/editor/inspector"
)

func TestInspectorFlags(t *testing.T) {
	e, _ := newTestEditor(t)
	st, _ := world.StoreOf(e.doc.World())
	before := [3]uint32{3, 5, 9}
	for i, bits := range before {
		e.selectRow(i, i > 0, false)
		obj, _ := st.Lookup(e.rows[i].id)
		if !st.Has(obj, physics.ColliderComponentID) {
			if _, err := st.Add(obj, physics.ColliderComponentID); err != nil {
				t.Fatal(err)
			}
		}
		st.Get(obj, physics.ColliderComponentID).(*physics.Collider).Mask = bits
	}
	ids := e.selectedIDs()
	check := func(want [3]uint32) {
		t.Helper()
		for i, id := range ids {
			obj, _ := st.Lookup(id)
			if got := st.Get(obj, physics.ColliderComponentID).(*physics.Collider).Mask; got != want[i] {
				t.Fatalf("entity %d mask %08x, want %08x", i, got, want[i])
			}
		}
	}
	snapshot, err := e.doc.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	e.openFields()
	root := e.fields
	for i, f := range root.rows {
		if f.Component == physics.ColliderComponentID && f.Schema.Name == "mask" {
			root.selected = i
			break
		}
	}
	mask := root.rows[root.selected]
	if !mask.Mixed || mask.MixedBits != 14 || scrubStep(mask) != 0 {
		t.Fatal("mask state", mask)
	}
	click := func(row int) {
		bounds := e.fields.packet(e.width, e.height).Bounds(e.width, e.height)
		e.handle(core.InputEvent{Kind: core.InputPress, Device: core.DeviceMouse}, false, float32(bounds.Min.X+30), float32(bounds.Min.Y+ui.FieldTop+row*ui.EditorRow+6))
	}
	page := root.packet(e.width, e.height)
	click(page.Selected)
	q := e.fields
	if q == nil || q.flags == nil || len(q.rows) != 33 || q.rows[32].Label != "Layer 32" || q.rows[32].Value != "[ ]" || q.rows[1].Value != "[x]" {
		t.Fatal("missing checkboxes")
	}
	click(1)
	e.shortcut(key(platform.KeyEscape))
	if e.fields != root || e.doc.Dirty() {
		t.Fatal("cancel applied changes")
	}
	e.shortcut(key(platform.KeyEnter))
	q = e.fields
	click(15)
	click(15)
	if q.selected != 15 || q.rows[15].Value != "[ ]" {
		t.Fatal("checkbox moved under pointer")
	}
	click(1) // turn off a shared bit
	click(2) // force a mixed bit on
	for _, state := range []string{"[x]", "[ ]", "[-]"} {
		click(3)
		if q.rows[3].Value != state {
			t.Fatal("mixed cycle", q.rows[3])
		}
	}
	e.shortcut(key(platform.KeyEnd))
	e.shortcut(key(platform.KeySpace))
	if e.doc.Dirty() || q.rows[32].Value != "[x]" {
		t.Fatal("bad preview")
	}
	check(before)
	e.shortcut(key(platform.KeyHome))
	e.shortcut(key(platform.KeyEnter))
	if e.fields != nil || e.doc.Revision() != 1 {
		t.Fatal("apply", q.message, e.status)
	}
	after := [3]uint32{0x80000002, 0x80000006, 0x8000000a}
	check(after)
	e.shortcut(ctrl(platform.KeyZ))
	check(before)
	got, err := e.doc.Snapshot()
	if err != nil || !bytes.Equal(got, snapshot) || e.doc.Dirty() {
		t.Fatal("undo did not restore full selection", err)
	}
	e.shortcut(ctrl(platform.KeyY))
	check(after)
	// A stale panel may not overwrite another edit.
	e.openFields()
	e.fields.selected = root.selected
	e.shortcut(key(platform.KeyEnter))
	e.shortcut(key(platform.KeySpace))
	if err := e.doc.Edit("concurrent", core.SetField(ids[0], physics.ColliderComponentID, 9, core.UintValue(1))); err != nil {
		t.Fatal(err)
	}
	e.shortcut(key(platform.KeyHome))
	e.shortcut(key(platform.KeyEnter))
	after[0] = 1
	check(after)
	if e.fields != nil || e.status != "Scene changed. Reopen the inspector." {
		t.Fatal("stale picker", e.status)
	}
}

func TestInspectorSchemaChoices(t *testing.T) {
	f := inspector.Field{Component: 1234567, Schema: core.FieldSchema{ID: 29, Kind: core.KindUint, Enum: "closed|held_open"}}
	if options := enumOptions(f); len(options) != 2 || options[1] != "Held open" || scrubStep(f) != 0 {
		t.Fatal(options)
	}
	f.Schema.Enum = ""
	if enumOptions(f) != nil || scrubStep(f) != 1 {
		t.Fatal("plain uint lost scrubbing")
	}
	f.Schema.Kind = core.KindUUID
	for ref, kind := range map[string]string{"entity": "entity", "asset:mesh": "gltf", "asset:material": "material", "asset:other": "asset", "": ""} {
		f.Schema.Reference = ref
		if got := referenceKind(f); got != kind {
			t.Fatal(ref, got)
		}
	}
}
