package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/core/contracts/ui"
	widgets "github.com/trogonengine/trogon/editor/ui"
)

func TestScenePicker(t *testing.T) {
	e := playEditor(t)
	original, file := e.doc, e.file
	e.shortcut(key(platform.KeyRight))
	want, err := original.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	save := func() {
		e.shortcut(chord{platform.KeyS, true, true})
		for _, k := range []uint16{platform.KeyD, platform.KeyE, platform.KeyM, platform.KeyO} {
			e.shortcut(key(k))
		}
		m := e.menuPacket()
		if len(m.Items) == 0 || m.Items[0].Label != "Create demo.scene" || widgets.EditorOverlay(e.packet()).RGBAAt(m.X+30, ui.EditorTop+ui.EditorRow+8).A != 255 {
			t.Fatal(m)
		}
		e.clickMenu(m.X+12, ui.EditorTop+ui.EditorRow+8)
	}
	save()
	if e.menu.picking() || e.file != file || !original.Dirty() {
		t.Fatal(e.status)
	}
	e.shortcut(ctrl(platform.KeyZ))
	save()
	if !e.menu.picking() {
		t.Fatal("overwrote copy")
	}
	e.shortcut(key(platform.KeyEscape))
	disk, err := os.ReadFile(filepath.Join(e.root, "demo.scene"))
	if err != nil || !bytes.Equal(disk, want) {
		t.Fatal("snapshot changed", err)
	}
	e.shortcut(ctrl(platform.KeyO))
	e.shortcut(key(platform.KeyD))
	e.shortcut(key(platform.KeyEnter))
	if e.file != "demo.scene" || e.doc == original || e.doc.Dirty() {
		t.Fatal(e.file, e.status)
	}
	got, err := e.doc.Snapshot()
	if err != nil || !bytes.Equal(got, want) {
		t.Fatal("open copy", err)
	}
	e.shortcut(ctrl(platform.KeyTab))
	if e.doc != original || e.doc.Dirty() {
		t.Fatal("lost source history", e.status)
	}
	e.shortcut(ctrl(platform.KeyY))
	if !original.Dirty() {
		t.Fatal("lost redo")
	}
}

func TestScenePickerRejectsReplacedFile(t *testing.T) {
	e := playEditor(t)
	doc := e.doc
	e.shortcut(ctrl(platform.KeyO))
	e.shortcut(key(platform.KeyG))
	path := filepath.Join(e.root, "gallery.scene")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(e.root, "maps.scene"), path); err != nil {
		t.Skip(err)
	}
	e.shortcut(key(platform.KeyEnter))
	if e.doc != doc || !e.menu.picking() {
		t.Fatal("opened symlink", e.status)
	}
}
