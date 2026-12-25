package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/core/contracts/ui"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/trogon/editor/inspector"
	"github.com/trogonengine/trogon/editor/material"
)

func openColour(t *testing.T, e *editor, component core.ComponentID) int {
	t.Helper()
	e.openFields()
	for i, f := range e.fields.rows {
		if f.Component == component && f.Schema.Colour && f.Lane == inspector.ColourLane {
			e.fields.selected = i
			return i
		}
	}
	t.Fatal("missing colour picker")
	return 0
}

func TestInspectorColour(t *testing.T) {
	e, _ := newTestEditor(t)
	st, _ := world.StoreOf(e.doc.World())
	id := e.rows[e.selected].id
	mesh := func() *gfx.MeshInstance {
		obj, _ := st.Lookup(id)
		return st.Get(obj, gfx.MeshInstanceComponentID).(*gfx.MeshInstance)
	}
	mesh().Color = [4]float32{4, 1, 0.00012345678, .25}
	before := mesh().Color
	i := openColour(t, e, gfx.MeshInstanceComponentID)
	line := func() ui.FieldLine {
		p := e.fields.packet(e.width, e.height)
		return p.Rows[i-p.First]
	}
	if l := line(); !l.HasSwatch || l.Swatch != ([4]byte{255, 137, 0, 64}) || l.Value != "#FF8900" || !strings.Contains(l.Label, "×4") || scrubStep(e.fields.rows[i]) != 0 {
		t.Fatal(l)
	}
	e.shortcut(key(platform.KeyEnter))
	enterText(e, "#FF8800")
	if l := line(); l.Swatch != ([4]byte{255, 136, 0, 64}) || mesh().Color != before || e.doc.Dirty() {
		t.Fatal("preview", l)
	}
	e.shortcut(key(platform.KeyEnter))
	want := before
	want[1] = material.Linear(136) * 4
	if mesh().Color != want {
		t.Fatal(mesh().Color, want, e.status)
	}
	e.shortcut(ctrl(platform.KeyZ))
	if mesh().Color != before || e.doc.Dirty() {
		t.Fatal("undo")
	}
	i = openColour(t, e, gfx.MeshInstanceComponentID)
	e.shortcut(key(platform.KeyEnter))
	enterText(e, "#ff8900")
	e.shortcut(key(platform.KeyEnter))
	if mesh().Color != before || e.doc.Dirty() || e.fields != nil {
		t.Fatal("unchanged display bytes were quantized")
	}
	i = openColour(t, e, gfx.MeshInstanceComponentID)
	e.shortcut(key(platform.KeyEnter))
	enterText(e, "#FFFFFF00")
	e.shortcut(key(platform.KeyEnter))
	if e.fields == nil || e.fields.message == "" || e.doc.Dirty() {
		t.Fatal("invalid hex accepted")
	}
	e.shortcut(key(platform.KeyEscape))
	e.fields.selected = i + 4
	e.shortcut(key(platform.KeyEnter))
	enterText(e, ".5")
	if l := line(); l.Swatch[3] != 128 {
		t.Fatal("linear alpha", l)
	}
	e.shortcut(key(platform.KeyEscape))
	e.fields.selected = i + 1
	e.fields.scrub = &fieldScrub{first: max(0, i-1), origin: 100}
	e.moveField(core.InputEvent{Kind: core.InputPointer}, 500)
	if l := line(); !strings.Contains(l.Label, "×8") || mesh().Color != before {
		t.Fatal("linear preview", l)
	}
	e.moveField(core.InputEvent{Kind: core.InputRelease}, 500)
	want = before
	want[0] = 8
	if mesh().Color != want {
		t.Fatal("HDR was clipped", mesh().Color)
	}
}

func TestInspectorColourMixed(t *testing.T) {
	e, _ := newTestEditor(t)
	st, _ := world.StoreOf(e.doc.World())
	before := [2][4]float32{{2, 0, 0, .125}, {0, 0, 6, .75}}
	for i, c := range before {
		e.selectRow(i, i != 0, false)
		obj, _ := st.Lookup(e.rows[i].id)
		if !st.Has(obj, gfx.MeshInstanceComponentID) {
			if _, err := st.Add(obj, gfx.MeshInstanceComponentID); err != nil {
				t.Fatal(err)
			}
		}
		st.Get(obj, gfx.MeshInstanceComponentID).(*gfx.MeshInstance).Color = c
	}
	snapshot, err := e.doc.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	ids := e.selectedIDs()
	i := openColour(t, e, gfx.MeshInstanceComponentID)
	p := e.fields.packet(e.width, e.height)
	line := p.Rows[p.Selected]
	if line.Value != "Mixed" || line.HasSwatch || !e.fields.rows[i+1].Mixed || e.fields.rows[i+2].Mixed || !e.fields.rows[i+4].Mixed {
		t.Fatal(line)
	}
	e.shortcut(key(platform.KeyEnter))
	enterText(e, "00FF80")
	e.shortcut(key(platform.KeyEnter))
	if e.doc.Revision() != 1 {
		t.Fatal(e.status)
	}
	for i, id := range ids {
		obj, _ := st.Lookup(id)
		got := st.Get(obj, gfx.MeshInstanceComponentID).(*gfx.MeshInstance).Color
		scale := max(before[i][0], before[i][2])
		if got != ([4]float32{0, scale, scale * material.Linear(128), before[i][3]}) {
			t.Fatal(i, got)
		}
	}
	e.shortcut(ctrl(platform.KeyZ))
	got, err := e.doc.Snapshot()
	if err != nil || !bytes.Equal(got, snapshot) || e.doc.Dirty() {
		t.Fatal("batch undo", err)
	}
}

func TestInspectorColourLight(t *testing.T) {
	e, _ := newTestEditor(t)
	e.shortcut(ctrl(platform.KeyL))
	st, _ := world.StoreOf(e.doc.World())
	id := e.rows[e.selected].id
	light := func() *gfx.SceneLight {
		obj, _ := st.Lookup(id)
		return st.Get(obj, gfx.SceneLightComponentID).(*gfx.SceneLight)
	}
	light().Color = [3]float32{.25, .5, 1}
	light().Intensity = 87
	openColour(t, e, gfx.SceneLightComponentID)
	p := e.fields.packet(e.width, e.height)
	if l := p.Rows[p.Selected]; l.Swatch != ([4]byte{137, 188, 255, 255}) {
		t.Fatal(l)
	}
	e.shortcut(key(platform.KeyEnter))
	enterText(e, "8080FF")
	e.shortcut(key(platform.KeyEnter))
	if got := light(); got.Intensity != 87 || got.Color != ([3]float32{material.Linear(128), material.Linear(128), 1}) {
		t.Fatal(got, e.status)
	}
}

func TestInspectorColourGesture(t *testing.T) {
	e, _ := newTestEditor(t)
	before, err := e.doc.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	clean := func() {
		t.Helper()
		got, err := e.doc.Snapshot()
		if err != nil || e.doc.Dirty() || !bytes.Equal(got, before) {
			t.Fatal("unexpected colour edit", err)
		}
	}
	for _, mode := range []string{"escape", "blur", "apply"} {
		i := openColour(t, e, gfx.MeshInstanceComponentID)
		p := e.fields
		p.selected = i + 1
		page := e.packet().Fields
		shown := page.Rows[i-page.First]
		bounds := page.Bounds(e.width, e.height)
		send := func(kind core.InputKind, dx int) {
			e.handle(core.InputEvent{Kind: kind, Device: core.DeviceMouse}, false, float32(bounds.Min.X+30+dx), float32(bounds.Min.Y+ui.FieldTop+ui.EditorRow*page.Selected+12))
		}
		send(core.InputPress, 0)
		for j := range 100 {
			send(core.InputPointer, j+1)
		}
		preview := e.packet().Fields.Rows[i-page.First]
		if !preview.HasSwatch || shown == preview {
			t.Fatal("missing swatch preview", shown, preview)
		}
		clean()
		switch mode {
		case "escape":
			e.shortcut(key(platform.KeyEscape))
		case "blur":
			e.handle(core.InputEvent{Kind: core.InputFocus}, false, 0, 0)
		}
		send(core.InputRelease, 100)
		if mode == "apply" {
			if e.doc.Revision() != 1 || !e.doc.Dirty() {
				t.Fatal("expected one colour edit")
			}
			e.shortcut(ctrl(platform.KeyZ))
		}
		clean()
	}
}
