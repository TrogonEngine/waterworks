package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/core/contracts/world"
	widgets "github.com/trogonengine/trogon/editor/ui"
)

func TestConflictViewRetry(t *testing.T) {
	e, root := newTestEditor(t)
	path := filepath.Join(root, e.file)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	edit := func(x float32) {
		p := e.position()
		p[0] = x
		check(e.doc.Edit("move", core.SetField(e.rows[e.selected].id, world.TransformComponentID, 1, core.Vec3Value(p))))
	}
	snapshot := func() []byte { b, err := e.doc.Snapshot(); check(err); return b }
	edit(33)
	a := snapshot()
	edit(44)
	b := snapshot()
	edit(55)
	check(os.WriteFile(path, a, 0600))
	e.shortcut(ctrl(platform.KeyS))
	p := e.packet()
	if p.Conflict == nil || !bytes.Contains([]byte(p.Conflict.Theirs), []byte("33")) || widgets.EditorOverlay(p).RGBAAt(720, 450).A == 0 {
		t.Fatal("missing conflict", p.Conflict, e.status)
	}
	e.shortcut(key(platform.KeyEscape))
	if e.conflict != nil || !e.doc.Dirty() {
		t.Fatal("cancel")
	}
	e.shortcut(ctrl(platform.KeyS))
	check(os.WriteFile(path, b, 0600))
	e.shortcut(key(platform.KeyLeft))
	got, err := os.ReadFile(path)
	check(err)
	if !bytes.Equal(got, b) || e.conflict == nil || e.position()[0] != 55 || !e.doc.Dirty() {
		t.Fatal("stale write", e.status)
	}
	e.shortcut(key(platform.KeyRight))
	if e.conflict != nil || e.doc.Dirty() || e.position()[0] != 44 || !bytes.Equal(snapshot(), b) {
		t.Fatal("resolution", e.status)
	}
}
