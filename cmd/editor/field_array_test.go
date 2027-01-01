package main

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"uuid"

	loader "github.com/trogonengine/trogon/assets"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/trogon/core/contracts/world/worldtest"
)

type arrayPlugin struct{ core.BasePlugin }

func (arrayPlugin) ID() string                  { return "test.arrays" }
func (arrayPlugin) Requires() []core.Capability { return []core.Capability{world.Capability} }
func (arrayPlugin) Build(app *core.App) error {
	a := worldtest.NewArrays()
	values, err := core.NewArray(core.KindUint, []core.Value{core.UintValue(10), core.UintValue(20)})
	if err != nil {
		return err
	}
	a[0] = values
	return world.Register(app, world.Define(a))
}

func arrayEditor(t *testing.T) (*editor, func(int) *worldtest.Arrays) {
	t.Helper()
	e, root := testEditorPlugins(t, arrayPlugin{})
	e.root = root
	st, _ := world.StoreOf(e.doc.World())
	for i := range 2 {
		e.selectRow(i, i > 0, false)
		obj, _ := st.Lookup(e.rows[i].id)
		if _, err := st.Add(obj, worldtest.ArraysComponentID); err != nil {
			t.Fatal(err)
		}
	}
	ids := e.selectedIDs()
	return e, func(i int) *worldtest.Arrays {
		obj, _ := st.Lookup(ids[i])
		return st.Get(obj, worldtest.ArraysComponentID).(*worldtest.Arrays)
	}
}

func openArrayField(t *testing.T, e *editor, field core.FieldID) *schemaPanel {
	t.Helper()
	e.shortcut(ctrl(platform.KeyI))
	for i, f := range e.fields.rows {
		if f.Component == worldtest.ArraysComponentID && f.Schema.ID == field {
			e.fields.selected = i
			e.shortcut(key(platform.KeyEnter))
			return e.fields
		}
	}
	t.Fatal("missing array")
	return nil
}

func TestInspectorArray(t *testing.T) {
	e, get := arrayEditor(t)
	initial, err := e.doc.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	n := core.ArrayTableLen()
	p := openArrayField(t, e, 1)
	if p.array == nil || p.rowCount() != 4 || p.row(1).Value != "10" {
		t.Fatal("wrong list")
	}
	e.shortcut(key(platform.KeyInsert))
	enterText(e, "18446744073709551616")
	e.shortcut(key(platform.KeyEnter))
	if p.message == "" || p.history == nil || len(p.array.values) != 2 {
		t.Fatal("out of range")
	}
	e.shortcut(ctrl(platform.KeyA))
	enterText(e, "30")
	e.shortcut(key(platform.KeyEnter))
	e.shortcut(ctrl(platform.KeyUp))
	if p.row(2).Value != "30" || p.row(3).Value != "20" {
		t.Fatal("reorder")
	}
	e.shortcut(ctrl(platform.KeyDown))
	e.shortcut(ctrl(platform.KeyUp))
	e.shortcut(key(platform.KeyDown))
	e.shortcut(key(platform.KeyDelete))
	e.shortcut(key(platform.KeyUp))
	e.shortcut(key(platform.KeyEnter))
	enterText(e, "40")
	e.shortcut(key(platform.KeyEnter))
	want := []core.Value{core.UintValue(10), core.UintValue(40)}
	if !slices.Equal(p.array.values, want) || p.row(2).Value != "40" || e.doc.Dirty() || core.ArrayTableLen() != n {
		t.Fatal("draft", p.array.values)
	}
	e.shortcut(key(platform.KeyHome))
	e.shortcut(key(platform.KeyEnter))
	if e.fields != nil || e.doc.Revision() != 1 {
		t.Fatal("commit", p.message, e.status)
	}
	saved, err := e.doc.Snapshot()
	if err != nil || bytes.Equal(initial, saved) {
		t.Fatal("edit missing from scene", err)
	}
	for i := range 2 {
		a := get(i)[0]
		if a.Len() != 2 || a.At(0) != want[0] || a.At(1) != want[1] {
			t.Fatal(a)
		}
	}
	e.shortcut(ctrl(platform.KeyZ))
	got, err := e.doc.Snapshot()
	if err != nil || !bytes.Equal(got, initial) || get(0)[0].At(1).Uint() != 20 || get(1)[0].At(1).Uint() != 20 || e.doc.Dirty() {
		t.Fatal("undo", err)
	}
	e.shortcut(ctrl(platform.KeyY))
	if get(0)[0].At(1).Uint() != 40 || get(1)[0].At(1).Uint() != 40 {
		t.Fatal("redo")
	}
}

func TestInspectorArrayCancel(t *testing.T) {
	e, get := arrayEditor(t)
	p := openArrayField(t, e, 1)
	e.shortcut(key(platform.KeyDelete))
	e.shortcut(key(platform.KeyDelete))
	if len(p.array.values) != 0 || p.rowCount() != 2 {
		t.Fatal("empty")
	}
	e.shortcut(key(platform.KeyEscape))
	e.shortcut(key(platform.KeyEscape))
	if e.doc.Dirty() || get(0)[0].Len() != 2 {
		t.Fatal("cancel")
	}
	openArrayField(t, e, 1)
	e.shortcut(key(platform.KeyDelete))
	a, err := core.NewArray(core.KindUint, []core.Value{core.UintValue(77)})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.doc.Edit("remote", core.SetField(e.rows[0].id, worldtest.ArraysComponentID, 1, core.ArrayValue(a))); err != nil {
		t.Fatal(err)
	}
	e.shortcut(key(platform.KeyHome))
	e.shortcut(key(platform.KeyEnter))
	if e.fields != nil || get(0)[0] != a || get(1)[0].Len() != 2 {
		t.Fatal("stale list")
	}
	p = openArrayField(t, e, 1)
	if p.array != nil || p.message == "" || !p.rows[p.selected].Mixed {
		t.Fatal("mixed list overwritten")
	}
}

func TestInspectorArrayReference(t *testing.T) {
	e, get := arrayEditor(t)
	p := openArrayField(t, e, 3)
	if p.array == nil || p.rowCount() != 2 {
		t.Fatal("empty list")
	}
	e.shortcut(key(platform.KeyEnter))
	q := e.fields
	if q.back != p || len(q.choices) < 2 {
		t.Fatal("no entity picker")
	}
	id := q.choices[1].id
	q.selected = 1
	q.choices[1].id = uuid.NewV4()
	e.shortcut(key(platform.KeyEnter))
	if q.message == "" || e.fields != q || len(p.array.values) != 0 {
		t.Fatal("dangling entity accepted")
	}
	q.choices[1].id = id
	e.shortcut(key(platform.KeyEnter))
	if e.fields != p || len(p.array.values) != 1 || p.array.values[0].UUID() != id || e.doc.Dirty() {
		t.Fatal("draft")
	}
	e.shortcut(key(platform.KeyHome))
	e.shortcut(key(platform.KeyEnter))
	if e.fields != nil || get(0)[2].Len() != 1 || get(1)[2].Len() != 1 || get(0)[2].At(0).UUID() != id || get(1)[2].At(0).UUID() != id {
		t.Fatal("commit", p.message)
	}
	e.shortcut(ctrl(platform.KeyZ))
	if get(0)[2].Len() != 0 || get(1)[2].Len() != 0 || e.doc.Dirty() {
		t.Fatal("undo")
	}
}

func TestInspectorArrayLimit(t *testing.T) {
	e, get := arrayEditor(t)
	p := openArrayField(t, e, 1)
	for range 6 {
		e.shortcut(key(platform.KeyInsert))
		enterText(e, "18446744073709551615")
		e.shortcut(key(platform.KeyEnter))
	}
	e.shortcut(key(platform.KeyInsert))
	if p.message == "" || p.history != nil || len(p.array.values) != 8 || p.row(8).Value != "18446744073709551615" {
		t.Fatal("item limit or precision")
	}
	e.shortcut(key(platform.KeyEscape))
	e.shortcut(key(platform.KeyEscape))
	if get(0)[0].Len() != 2 || e.doc.Dirty() {
		t.Fatal("cancel")
	}
}

func TestInspectorArrayVectorText(t *testing.T) {
	e, get := arrayEditor(t)
	for _, tc := range []struct {
		field core.FieldID
		text  string
		want  core.Value
	}{
		{2, "[1.25,-2,3]", core.Vec3Value([3]float32{1.25, -2, 3})},
		{5, "água 給水", core.TextValue(core.MustText("água 給水"))},
		{5, "", core.TextValue(0)},
	} {
		p := openArrayField(t, e, tc.field)
		e.shortcut(key(platform.KeyEnter))
		enterText(e, tc.text)
		e.shortcut(key(platform.KeyEnter))
		e.shortcut(key(platform.KeyHome))
		e.shortcut(key(platform.KeyEnter))
		a := get(0)[tc.field-1]
		if e.fields != nil || a.Len() != 1 || a.At(0) != tc.want {
			t.Fatal(tc.text, p.message)
		}
		e.shortcut(ctrl(platform.KeyZ))
		if get(1)[tc.field-1].Len() != 0 || e.doc.Dirty() {
			t.Fatal("undo")
		}
	}
}

func TestInspectorArrayAsset(t *testing.T) {
	e, get := arrayEditor(t)
	e.meshes = &meshLibrary{root: e.root, source: loader.NewMemSource()}
	if err := os.Mkdir(filepath.Join(e.root, "assets"), 0755); err != nil {
		t.Fatal(err)
	}
	item, err := assetCommand(t.Context(), e.root, "../../assets/rooms/room1/block.gltf", "", "Block.gltf")
	if err != nil {
		t.Fatal(err)
	}
	p := openArrayField(t, e, 4)
	e.shortcut(key(platform.KeyInsert))
	q := e.fields
	if q.back != p || len(q.choices) != 1 || q.choices[0].id != meshID(item) {
		t.Fatal("wrong picker", p.message)
	}
	q.choices[0].item.Importer = "material"
	e.shortcut(key(platform.KeyEnter))
	if e.fields != q || q.message == "" || len(p.array.values) != 0 {
		t.Fatal("wrong asset kind")
	}
	q.choices[0].item = item
	e.shortcut(key(platform.KeyEnter))
	if e.fields != p || len(p.array.values) != 1 || e.doc.Dirty() {
		t.Fatal("mesh draft", q.message)
	}
	e.shortcut(key(platform.KeyHome))
	e.shortcut(key(platform.KeyEnter))
	if e.fields != nil || get(0)[3].Len() != 1 || get(0)[3].At(0).UUID() != meshID(item) {
		t.Fatal("mesh commit", p.message)
	}
	e.shortcut(ctrl(platform.KeyZ))
	if e.doc.Dirty() || get(1)[3].Len() != 0 {
		t.Fatal("mesh undo")
	}
}

func TestInspectorArrayPage(t *testing.T) {
	e, _ := arrayEditor(t)
	p := openArrayField(t, e, 5)
	// Exercise the maximum page without retaining a test-only 65k array.
	p.array.values = make([]core.Value, core.MaxArrayLen)
	for i := range p.array.values {
		p.array.values[i] = core.TextValue(0)
	}
	p.array.values[core.MaxArrayLen-1] = core.TextValue(core.MustText("last"))
	e.shortcut(key(platform.KeyEnd))
	e.shortcut(key(platform.KeyUp))
	page := p.packet(e.width, e.height)
	if page.Total != core.MaxArrayLen+2 || page.Rows[page.Selected].Value != "last" || page.Selected != len(page.Rows)-2 {
		t.Fatal("last page", page)
	}
	e.shortcut(key(platform.KeyDelete))
	page = p.packet(e.width, e.height)
	if page.Total != core.MaxArrayLen+1 || page.Rows[page.Selected].Label != "Add item" || e.doc.Dirty() {
		t.Fatal("delete at end", page)
	}
}

func TestInspectorArrayChoices(t *testing.T) {
	e, _ := arrayEditor(t)
	for _, flags := range []bool{false, true} {
		p := openArrayField(t, e, 1)
		// Project additional semantic hints onto the same uint list.
		p.array.values = nil
		if flags {
			p.array.field.Schema.Flags = "idle|moving"
		} else {
			p.array.field.Schema.Enum = "idle|moving"
		}
		e.shortcut(key(platform.KeyInsert))
		q := e.fields
		if q.back != p {
			t.Fatal("missing picker")
		}
		e.shortcut(key(platform.KeyDown))
		want := uint64(1)
		if flags {
			want = 2
			e.shortcut(key(platform.KeySpace))
			e.shortcut(key(platform.KeyHome))
		}
		e.shortcut(key(platform.KeyEnter))
		page := p.packet(e.width, e.height)
		if e.fields != p || len(p.array.values) != 1 || p.array.values[0].Uint() != want || page.Rows[1].Value != "Moving" || e.doc.Dirty() {
			t.Fatal("choice", page)
		}
		e.shortcut(key(platform.KeyEscape))
		e.shortcut(key(platform.KeyEscape))
	}
}
