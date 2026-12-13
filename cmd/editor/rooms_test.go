package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/trogonengine/core/contracts/platform"
	"github.com/trogonengine/editor/document"
)

func TestEditorRoomRoundTrip(t *testing.T) {
	e := playEditor(t)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	read := func() []byte {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(e.root, e.file))
		check(err)
		return data
	}
	next := func(want string) {
		t.Helper()
		e.shortcut(ctrl(platform.KeyTab))
		if e.file != want || len(e.rows) == 0 {
			t.Fatalf("want %s, opened %s: %s", want, e.file, e.status)
		}
	}
	next("sluice.scene")
	next("pumps.scene")
	next("gallery.scene")
	original := read()
	selectLamp := func() {
		for i, r := range e.rows {
			if r.name == "slate lamp" {
				e.selected = i
				return
			}
		}
		t.Fatal("missing lamp")
	}
	selectLamp()
	before := e.position()
	e.shortcut(key(platform.KeyRight))
	after := e.position()
	if before == after || !e.doc.Dirty() {
		t.Fatal("edit", e.status)
	}
	next("store.scene")
	stock, err := e.doc.Snapshot()
	check(err)
	if !bytes.Equal(stock, read()) {
		t.Fatal("store anchors or prefab instances changed on open")
	}
	check(e.startPlay())
	found := false
	for _, b := range e.play.sim.Blocks() {
		if b.Name == "slate lamp" && b.Center == after {
			found = true
		}
	}
	check(e.stopPlay())
	if !found {
		t.Fatal("PIE lost an unsaved change in another room")
	}
	next("maps.scene")
	next("depot.scene")
	next("yard.scene")
	next("waterworks.scene")
	next("sluice.scene")
	next("pumps.scene")
	next("gallery.scene")
	selectLamp()
	if e.position() != after || !bytes.Equal(read(), original) {
		t.Fatal("navigation lost or saved edits")
	}
	check(e.doc.Save())
	saved := read()
	if bytes.Equal(saved, original) {
		t.Fatal("save did not write changed lamp")
	}
	check(e.doc.Undo())
	check(e.doc.Save())
	if !bytes.Equal(read(), original) {
		t.Fatal("undo did not restore the original scene bytes")
	}
	check(e.doc.Redo())
	check(e.doc.Save())
	app := e.doc.World().App()
	check(e.doc.Close())
	reopened, err := document.Open(app, e.root, e.file, false)
	check(err)
	canonical, err := reopened.Snapshot()
	check(err)
	if !bytes.Equal(canonical, saved) {
		t.Fatal("saved room did not reopen equal")
	}
}

func TestOverrideAndRevert(t *testing.T) {
	e := playEditor(t)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	for range 4 {
		check(e.nextRoom())
	}
	if e.file != "store.scene" || len(e.rows) < 9145 {
		t.Fatal("missing rack instances", e.file, len(e.rows))
	}
	original, err := os.ReadFile(filepath.Join(e.root, e.file))
	check(err)
	selectBottle := func(ed *editor) {
		for i, r := range ed.rows {
			if r.name == "07/03/bottle 47" {
				ed.selected = i
				return
			}
		}
		t.Fatal("target missing")
	}
	selectBottle(e)
	id := e.rows[e.selected].id
	e.shortcut(ctrl(platform.KeyT))
	if !e.doc.Dirty() {
		t.Fatal(e.status)
	}
	check(e.startPlay())
	stock := e.play.sim.Inventory()
	if stock.Bottles[6][2][46].ID != id || stock.Tint[6][2][46] != [4]float32{1, .29, .04, 1} || stock.Tint[5][2][46] != [4]float32{1, 1, 1, 1} {
		t.Fatal("tint escaped instance", stock.Tint[6][2][46], stock.Tint[5][2][46])
	}
	check(e.stopPlay())
	check(e.doc.Save())
	data, err := os.ReadFile(filepath.Join(e.root, e.file))
	check(err)
	if len(data) > len(original)+300 || bytes.Count(data, []byte(`"field": "color"`)) != 1 {
		t.Fatal("expected one sparse override", len(data)-len(original))
	}
	for _, d := range e.opened {
		check(d.Close())
	}
	reopened := launchWorkspace(t, e.root, true)
	selectBottle(reopened)
	reopened.shortcut(chord{platform.KeyT, true, true})
	if !reopened.doc.Dirty() {
		t.Fatal(reopened.status)
	}
	base, err := reopened.doc.Snapshot()
	check(err)
	if !bytes.Equal(base, original) {
		t.Fatal("revert did not restore the source bytes")
	}
	check(reopened.doc.Undo())
	restored, err := reopened.doc.Snapshot()
	check(err)
	if !bytes.Equal(restored, data) {
		t.Fatal("undo did not restore the override")
	}
	check(reopened.doc.Redo())
	check(reopened.doc.Save())
}
