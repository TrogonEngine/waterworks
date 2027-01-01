package main

import (
	"bytes"
	"github.com/go-gl/mathgl/mgl32"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/core/contracts/physics"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/core/contracts/world"
	store "github.com/trogonengine/trogon/core/world"
	"github.com/trogonengine/trogon/editor/document"
	widgets "github.com/trogonengine/trogon/editor/ui"
	"github.com/trogonengine/waterworks/game/rooms"
)

type components struct{ core.BasePlugin }

func (components) ID() string                  { return "preview.types" }
func (components) Requires() []core.Capability { return []core.Capability{world.Capability} }
func (components) Build(a *core.App) error {
	return world.Register(a, world.Define[physics.Collider](physics.DefaultCollider()), world.Define[gfx.MeshInstance](gfx.DefaultMeshInstance()), world.Define[gfx.SceneLight](gfx.DefaultSceneLight()), world.Define[gfx.Camera](gfx.DefaultCamera()), world.Define[gfx.Sun](gfx.DefaultSun()))
}

func newTestEditor(t *testing.T) (*editor, string) {
	return testEditorPlugins(t)
}
func testEditorPlugins(t *testing.T, extra ...core.Plugin) (*editor, string) {
	t.Helper()
	a := core.NewApp(append([]core.Plugin{store.New(), components{}}, extra...)...)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(a.Start())
	t.Cleanup(func() { check(a.Shutdown()) })
	root := t.TempDir()
	file := "waterworks.scene"
	path := filepath.Join(root, file)
	check(os.WriteFile(path, rooms.Level(), 0600))
	d, err := document.Open(a, root, file, false)
	check(err)
	v, err := a.CreateWorld(core.WorldConfig{Name: "viewport", Mode: core.WorldEdit})
	check(err)
	e := &editor{file: file, doc: d, view: v, width: 1440, height: 900, angle: .43, distance: 11}
	check(e.buildPreview())
	e.refresh()
	return e, root
}
func TestEditorPreview(t *testing.T) {
	e, root := newTestEditor(t)
	d, file := e.doc, e.file
	a, path := d.World().App(), filepath.Join(root, file)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	frame := widgets.EditorOverlay(e.packet())
	if frame.RGBAAt(720, 450).A != 0 || frame.RGBAAt(30, 40).A != 255 {
		t.Fatal("viewport occluded or panels invisible")
	}
	e.selected = 1
	e.pick(593, 470)
	if e.rows[e.selected].name != "crate" {
		t.Fatal("picked", e.rows[e.selected].name)
	}
	press := func(key uint16, ctrl bool) {
		e.handle(core.InputEvent{Device: core.DeviceKeyboard, Code: key}, ctrl, 0, 0)
	}
	press(platform.KeyRight, false)
	if !d.Dirty() || e.position()[0] != -1.4 {
		t.Fatal(e.status, e.position())
	}
	press(platform.KeyZ, true)
	if d.Dirty() || e.position()[0] != -1.5 {
		t.Fatal("undo", e.status)
	}
	press(platform.KeyY, true)
	press(platform.KeyS, true)
	if d.Dirty() {
		t.Fatal(e.status)
	}
	b, err := os.ReadFile(path)
	check(err)
	if bytes.Equal(b, rooms.Level()) {
		t.Fatal("edit did not persist")
	}
	check(d.Close())
	d, err = document.Open(a, root, file, false)
	check(err)
	e.doc = d
	if e.position()[0] != -1.4 {
		t.Fatal("lost edit")
	}
	types := world.NewTypes()
	for _, ct := range world.EngineTypes() {
		check(types.Add(ct))
	}
	sc, err := world.ParseScene(b, types, nil)
	check(err)
	want, err := world.MarshalScene(sc, types)
	check(err)
	if !bytes.Equal(b, want) {
		t.Fatal("editor save fails scenefmt")
	}
}

func dragAxis(t *testing.T, e *editor, axis int, pixels float32, snap, cancel bool) {
	t.Helper()
	h := e.axes()[axis]
	if !h.Visible || !e.beginDrag(h.To[0], h.To[1]) {
		t.Fatalf("missing axis %d", axis)
	}
	revision := e.doc.Revision()
	end := e.drag.origin.Add(e.drag.unit.Mul(pixels))
	for i := range 20 {
		at := e.drag.origin.Add(e.drag.unit.Mul(pixels * float32(i) / 20))
		if _, err := e.previewDrag(at[0], at[1], snap); err != nil {
			t.Fatal(err)
		}
	}
	if e.doc.Revision() != revision {
		t.Fatal("preview changed the document")
	}
	e.endDrag(end[0], end[1], snap, cancel)
	expected := revision + 1
	if cancel {
		expected = revision
	}
	if e.doc.Revision() != expected {
		t.Fatalf("wrong revision %d: %s", e.doc.Revision(), e.status)
	}
}

func TestGizmoTranslateSnap(t *testing.T) {
	e, _ := newTestEditor(t)
	e.mode = translate
	initial := e.position()
	dragAxis(t, e, 0, 34, true, false)
	if e.position() != initial.Add(vec{.5, 0, 0}) {
		t.Fatal(e.position())
	}
	if err := e.doc.Undo(); err != nil || e.doc.Dirty() || e.position() != initial {
		t.Fatal("not one step", err)
	}
	dragAxis(t, e, 1, 76, false, true)
	if e.doc.Dirty() || e.position() != initial {
		t.Fatal("cancel changed document")
	}
}

func TestGizmoRotateLocal(t *testing.T) {
	e, _ := newTestEditor(t)
	e.mode = rotate
	e.local = true
	r := e.rows[e.selected]
	pre := mgl32.QuatRotate(.62, vec{0, 1, 0})
	if err := e.doc.Edit("mirror", core.SetField(r.id, world.TransformComponentID, 2, core.QuatValue([4]float32{pre.X(), pre.Y(), pre.Z(), pre.W})), core.SetField(r.id, world.TransformComponentID, 3, core.Vec3Value(vec{-1, 1, 1}))); err != nil {
		t.Fatal(err)
	}
	e.refresh()
	dragAxis(t, e, 0, 29, true, false)
	st, _ := world.StoreOf(e.doc.World())
	ent, _ := st.Lookup(r.id)
	tr := st.Get(ent, world.TransformComponentID).(*world.Transform)
	want := pre.Mul(mgl32.QuatRotate(math.Pi/6, vec{1, 0, 0}))
	if tr.Rotation.Rotate(vec{0, 1, 0}).Sub(want.Rotate(vec{0, 1, 0})).Len() > 1e-5 || tr.Scale[0] != -1 {
		t.Fatal(tr)
	}
	if err := e.doc.Undo(); err != nil || tr.Rotation != pre {
		t.Fatal(tr, err)
	}
}

func TestClipboardShortcuts(t *testing.T) {
	e, _ := newTestEditor(t)
	e.pick(593, 470)
	start := len(e.rows)
	original := e.rows[e.selected]
	press := func(k uint16) { e.handle(core.InputEvent{Device: core.DeviceKeyboard, Code: k}, true, 0, 0) }
	press(platform.KeyC)
	press(platform.KeyV)
	pasted := e.rows[e.selected]
	if len(e.rows) != start+1 || pasted.id == original.id || pasted.name != original.name || !pasted.mesh {
		t.Fatal("paste", pasted, e.status)
	}
	press(platform.KeyZ)
	v, _ := world.StoreOf(e.view)
	if len(e.rows) != start || v.Alive(pasted.proxy) {
		t.Fatal("undo", e.status)
	}
	press(platform.KeyY)
	if _, ok := v.Lookup(pasted.id); !ok || len(e.rows) != start+1 {
		t.Fatal("redo", e.status)
	}
}
