package main

import (
	"bytes"
	"testing"

	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/trogon/editor/document"
	"github.com/trogonengine/waterworks/game/session"
)

func TestAddBlock(t *testing.T) {
	e := playEditor(t)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	snapshot := func() []byte {
		t.Helper()
		data, err := e.doc.Snapshot()
		check(err)
		return data
	}
	original := snapshot()
	n := len(e.rows)
	e.focus = vec{2, 12, 3.2}
	check(e.addBlock())
	block := e.rows[e.selected]
	pos := vec{2, .5, 3.2}
	if !block.mesh || block.name != "Block 1" || len(e.rows) != n+1 || e.position() != pos || !e.doc.Dirty() || len(e.selectedIDs()) != 1 {
		t.Fatal(block, e.position(), e.status)
	}
	added := snapshot()
	e.shortcut(ctrl(platform.KeyZ))
	if len(e.rows) != n || e.doc.Dirty() || !bytes.Equal(snapshot(), original) {
		t.Fatal("undo changed the original scene", e.status)
	}
	e.shortcut(ctrl(platform.KeyY))
	if len(e.rows) != n+1 || !bytes.Equal(snapshot(), added) {
		t.Fatal("redo did not reproduce block", e.status)
	}
	check(e.startPlay())
	if err := e.addBlock(); err == nil || !bytes.Equal(snapshot(), added) {
		t.Fatal("adding a block in Play modified the scene")
	}
	for range 80 {
		e.pending = append(e.pending, session.Frame{Right: 1, Run: true})
		e.drivePlay()
	}
	x := e.play.sim.Position()[0]
	t.Logf("unsaved block at %v stopped Keeper at x=%.4f", pos, x)
	if x < 1.18 || x > 1.21 {
		t.Fatal("Keeper did not stop at the unsaved block", x)
	}
	check(e.stopPlay())
	check(e.doc.Save())
	check(e.doc.Close())
	d, err := document.Open(e.view.App(), e.root, e.file, false)
	check(err)
	e.doc = d
	if d.Dirty() || !bytes.Equal(snapshot(), added) {
		t.Fatal("saved scene did not round trip")
	}
	st, _ := world.StoreOf(d.World())
	obj, ok := st.Lookup(block.id)
	if !ok {
		t.Fatal("missing new block")
	}
	tr := st.Get(obj, world.TransformComponentID).(*world.Transform)
	if tr.Position != pos || tr.Scale != (vec{1, 1, 1}) {
		t.Fatal("wrong block dimensions", tr)
	}
	mesh := st.Get(obj, gfx.MeshInstanceComponentID).(*gfx.MeshInstance)
	for i := range st.Len() {
		o := st.At(i)
		if name, ok := st.Get(o, world.NameComponentID).(*world.Name); ok && name.Text.String() == "wall east" {
			if *mesh != *st.Get(o, gfx.MeshInstanceComponentID).(*gfx.MeshInstance) {
				t.Fatal("block uses different mesh or material", mesh)
			}
			return
		}
	}
	t.Fatal("missing reference wall")
}

func TestAddBlockNames(t *testing.T) {
	e, _ := newTestEditor(t)
	for i, name := range []string{"Block 1", "Block 2", "Block 3"} {

		if err := e.addBlock(); err != nil {
			t.Fatal(err)
		}
		if got, want := e.position()[0], []float32{0, 1.25, -1.25}[i]; got != want {
			t.Fatalf("repeated click at same focus gave x=%g, want %g", got, want)
		}
		if got := e.rows[e.selected].name; got != name {
			t.Fatalf("got %q, want %q", got, name)
		}
	}
}

func TestAddBlockJournal(t *testing.T) {
	e, root := newTestEditor(t)
	if err := e.addBlock(); err != nil {
		t.Fatal(err)
	}
	id := e.rows[e.selected].id
	if err := e.doc.Close(); err != nil {
		t.Fatal(err)
	}
	d, err := document.Open(e.view.App(), root, e.file, true)
	if err != nil {
		t.Fatal(err)
	}
	st, _ := world.StoreOf(d.World())
	if _, ok := st.Lookup(id); !ok || !d.Dirty() {
		t.Fatal("unsaved block missing after journal replay")
	}
	if err := d.Undo(); err != nil {
		t.Fatal(err)
	}
	if _, ok := st.Lookup(id); ok || d.Dirty() {
		t.Fatal("recovered creation was not a single undo step")
	}
}
