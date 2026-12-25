package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	loader "github.com/trogonengine/trogon/assets"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/trogon/editor/browser"
)

func startName(t *testing.T, e *editor) {
	t.Helper()
	e.shortcut(ctrl(platform.KeyI))
	if e.fields == nil {
		t.Fatal(e.status)
	}
	for i, f := range e.fields.rows {
		if f.Component == world.NameComponentID {
			for range i {
				e.shortcut(key(platform.KeyDown))
			}
			e.shortcut(key(platform.KeyEnter))
			return
		}
	}
	t.Fatal("name not present")
}

func enterText(e *editor, s string) {
	for _, r := range s {
		e.handle(core.InputEvent{Kind: core.InputText, Device: core.DeviceKeyboard, X: float32(r)}, false, 0, 0)
	}
}

func TestInspectorName(t *testing.T) {
	e, _ := newTestEditor(t)
	old := e.rows[e.selected]
	startName(t, e)
	enterText(e, "給水ポンプ𐐀")
	e.shortcut(key(platform.KeyBackspace))
	e.shortcut(ctrl(platform.KeyZ))
	e.shortcut(ctrl(platform.KeyY))
	if e.doc.Dirty() {
		t.Fatal("typing modified scene")
	}
	e.shortcut(key(platform.KeyEnter))
	if got := e.rows[e.selected]; got.id != old.id || got.name != "給水ポンプ" || e.doc.Revision() != 1 {
		t.Fatal(got.name, e.status)
	}
	e.shortcut(ctrl(platform.KeyZ))
	if got := e.rows[e.selected]; got.name != old.name || got.id != old.id || e.doc.Dirty() {
		t.Fatal("undo", got.name, e.status)
	}
	startName(t, e)
	enterText(e, "discard")
	e.shortcut(key(platform.KeyEscape))
	e.shortcut(key(platform.KeyEscape))
	if e.fields != nil || e.doc.Dirty() {
		t.Fatal("cancel")
	}
	startName(t, e)
	enterText(e, "stale")
	if err := e.doc.Edit("concurrent", core.SetField(old.id, world.NameComponentID, 1, core.TextValue(core.MustText("remote")))); err != nil {
		t.Fatal(err)
	}
	e.shortcut(key(platform.KeyEnter))
	e.refresh()
	if e.rows[e.selected].name != "remote" {
		t.Fatal("stale commit", e.status)
	}
}

func TestInspectorReferences(t *testing.T) {
	e, root := newTestEditor(t)
	e.root = root
	e.meshes = &meshLibrary{root: root, source: loader.NewMemSource()}
	if err := os.Mkdir(filepath.Join(root, "assets"), 0755); err != nil {
		t.Fatal(err)
	}
	add := func(src, dst string) browser.Item {
		item, err := assetCommand(t.Context(), root, "../../assets/rooms/room1/"+src, "", dst)
		if err != nil {
			t.Fatal(err)
		}
		return item
	}
	mesh := add("block.gltf", "Block.gltf")
	mat := add("crate.material", "Test.material")
	choose := func(component core.ComponentID, field core.FieldID) *schemaPanel {
		t.Helper()
		e.shortcut(ctrl(platform.KeyI))
		panel := e.fields
		for i, f := range panel.rows {
			if f.Component == component && f.Schema.ID == field {
				panel.selected = i
				e.shortcut(key(platform.KeyEnter))
				if e.fields == nil || e.fields.back != panel {
					t.Fatal("picker", panel.message)
				}
				return e.fields
			}
		}
		t.Fatal("missing reference")
		return nil
	}
	p := choose(gfx.MeshInstanceComponentID, 1)
	if len(p.rows) != 1 || p.choices[0].id != meshID(mesh) {
		t.Fatal("mesh filtering")
	}
	if err := e.bindReference(p.back.ids, p.back.rows[p.back.selected], referenceChoice{mat.ID.UUID(), mat}); err == nil || e.doc.Dirty() {
		t.Fatal("wrong type accepted")
	}
	e.shortcut(key(platform.KeyEnter))
	if !e.rows[e.selected].imported || e.rows[e.selected].shape != meshID(mesh) {
		t.Fatal("preview", p.message, e.status)
	}
	e.shortcut(ctrl(platform.KeyZ))
	if e.doc.Dirty() || e.rows[e.selected].imported {
		t.Fatal("mesh undo")
	}
	p = choose(gfx.MeshInstanceComponentID, 2)
	if len(p.rows) != 2 || p.choices[1].id != mat.ID.UUID() {
		t.Fatal("material filtering")
	}
	p.selected = 1
	e.shortcut(key(platform.KeyEnter))
	st, _ := world.StoreOf(e.doc.World())
	obj, _ := st.Lookup(e.rows[e.selected].id)
	if st.Get(obj, gfx.MeshInstanceComponentID).(*gfx.MeshInstance).Material != mat.ID.UUID() {
		t.Fatal("material", p.message)
	}
	e.shortcut(ctrl(platform.KeyZ))
	p = choose(world.ParentComponentID, 1)
	for _, choice := range p.choices {
		if choice.id == e.rows[e.selected].id {
			t.Fatal("self parent")
		}
	}
	p.selected = 0
	e.shortcut(key(platform.KeyEnter))
	obj, _ = st.Lookup(e.rows[e.selected].id)
	if st.Has(obj, world.ParentComponentID) {
		t.Fatal("detach", p.message)
	}
	e.shortcut(ctrl(platform.KeyZ))
	obj, _ = st.Lookup(e.rows[e.selected].id)
	if !st.Has(obj, world.ParentComponentID) || e.doc.Dirty() {
		t.Fatal("parent undo", e.status)
	}
}

func TestInspectorSchemaSelection(t *testing.T) {
	e, _ := newTestEditor(t)
	e.shortcut(ctrl(platform.KeyL))
	e.selectRow(1, true, false)
	e.openFields()
	for _, f := range e.fields.rows {
		if f.Component == gfx.SceneLightComponentID {
			t.Fatal("not a shared field")
		}
	}
	if !e.fields.rows[0].Mixed {
		t.Fatal("missing mixed lane")
	}
	e.shortcut(key(platform.KeyEnter))
	enterText(e, "1,5*2")
	e.shortcut(key(platform.KeyEnter))
	if p := e.packet(); p.Mixed[0] || p.XYZ[0] != 3 {
		t.Fatal(p.XYZ, e.status)
	}
	e.selectRow(0, false, false)
	e.openFields()
	for i, f := range e.fields.rows {
		if f.Component == gfx.SceneLightComponentID && f.Schema.Name == "type" {
			e.fields.selected = i
			e.shortcut(key(platform.KeyEnter))
			want := [...]string{"Point", "Spot", "Rect", "Disc", "Tube"}
			if len(e.fields.rows) != len(want) {
				t.Fatalf("light enum has %d entries, want %d", len(e.fields.rows), len(want))
			}
			for j, label := range want {
				if got := e.fields.rows[j].Label; got != label {
					t.Fatalf("light type %d = %q, want %q", j, got, label)
				}
			}
			e.shortcut(key(platform.KeyDown))
			e.shortcut(key(platform.KeyEnter))
			if !e.packet().LightSpot {
				t.Fatal("enum commit", e.status)
			}
			return
		}
	}
	t.Fatal("no type field")
}

type fieldClipTest struct {
	text string
	err  error
}

func (c *fieldClipTest) ClipboardRead() (string, error) { return c.text, c.err }
func (c *fieldClipTest) ClipboardWrite(s string) error {
	if c.err == nil {
		c.text = s
	}
	return c.err
}

func TestInspectorTextSelection(t *testing.T) {
	e, _ := newTestEditor(t)
	startName(t, e)
	p := e.fields
	clip := new(fieldClipTest)
	p.clip = clip
	enterText(e, "a𐐀給b")
	e.shortcut(key(platform.KeyLeft))
	for range 2 {
		e.shortcut(chord{key: platform.KeyLeft, shift: true})
	}
	e.shortcut(ctrl(platform.KeyC))
	if clip.text != "𐐀給" {
		t.Fatal(clip.text)
	}
	clip.err = os.ErrPermission
	e.shortcut(ctrl(platform.KeyX))
	if p.message == "" || p.history[p.cursor].text != "a𐐀給b" {
		t.Fatal("failed cut deleted text")
	}
	clip.err = nil
	e.shortcut(ctrl(platform.KeyX))
	if p.history[p.cursor].text != "ab" {
		t.Fatal(p.history)
	}
	e.shortcut(ctrl(platform.KeyZ))
	e.shortcut(ctrl(platform.KeyC))
	if clip.text != "𐐀給" {
		t.Fatal("selection lost")
	}
	e.shortcut(ctrl(platform.KeyY))
	e.shortcut(key(platform.KeyHome))
	e.shortcut(key(platform.KeyDelete))
	e.shortcut(key(platform.KeyEnd))
	e.shortcut(ctrl(platform.KeyV))
	e.shortcut(key(platform.KeyLeft))
	enterText(e, "ç")
	if p.history[p.cursor].text != "b𐐀ç給" || e.doc.Dirty() {
		t.Fatal(p.history)
	}
	e.shortcut(ctrl(platform.KeyA))
	before := p.history[p.cursor]
	for _, bad := range []string{"", "a\nb", "\xff", strings.Repeat("é", 129)} {
		clip.text = bad
		e.shortcut(ctrl(platform.KeyV))
		if p.history[p.cursor] != before {
			t.Fatal("invalid paste changed field")
		}
	}
	e.shortcut(key(platform.KeyEnter))
	if e.rows[e.selected].name != "b𐐀ç給" || e.doc.Revision() != 1 {
		t.Fatal(e.status)
	}
	startName(t, e)
	e.shortcut(ctrl(platform.KeyZ))
	if e.doc.Revision() != 1 || !e.doc.Dirty() {
		t.Fatal("local undo reached document")
	}
}
