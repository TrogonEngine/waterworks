package main

import (
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/core/contracts/ui"
	widgets "github.com/trogonengine/trogon/editor/ui"
	"testing"
)

func TestCommandRegistry(t *testing.T) {
	e, _ := newTestEditor(t)
	ids, bindings := map[string]bool{}, map[chord]bool{}
	for _, c := range commands {
		if c.id == "" || c.label == "" || c.group == "" || c.binding.String() == "" || ids[c.id] || bindings[c.binding] {
			t.Fatalf("invalid registration %+v", c)
		}
		ids[c.id], bindings[c.binding] = true, true
	}
	e.shortcut(key(platform.KeyRight))
	if !e.doc.Dirty() {
		t.Fatal("shortcut didn't move entity")
	}
	if !e.clickMenu(ui.MenuStart+ui.MenuTab+10, 18) {
		t.Fatal("Edit menu")
	}
	m := e.menuPacket()
	if m.Title != "Edit" || m.Items[0].Shortcut != "Ctrl+Z" {
		t.Fatal(m)
	}
	e.clickMenu(m.X+12, ui.EditorTop+ui.EditorRow+10)
	if e.doc.Dirty() {
		t.Fatal("undo click")
	}
	e.shortcut(chord{platform.KeyZ, true, true})
	if !e.doc.Dirty() {
		t.Fatal("redo")
	}
	e.shortcut(chord{platform.KeyP, true, true})
	for _, k := range []uint16{platform.KeyU, platform.KeyN, platform.KeyD, platform.KeyO} {
		e.shortcut(key(k))
	}
	m = e.menuPacket()
	if len(m.Items) != 1 || m.Items[0].Label != "Undo" {
		t.Fatal(m)
	}
	if widgets.EditorOverlay(e.packet()).RGBAAt(m.X+30, ui.EditorTop+ui.EditorRow+8).A != 255 {
		t.Fatal("missing palette")
	}
	e.shortcut(key(platform.KeyEnter))
	if e.doc.Dirty() || e.menu.group != "" || e.angle != .43 {
		t.Fatal("palette leaked keys or missed undo")
	}
}

func TestCommandPlayScope(t *testing.T) {
	e := playEditor(t)
	e.shortcut(key(platform.KeyF1 + 4))
	if e.play == nil {
		t.Fatal(e.status)
	}
	e.shortcut(key(platform.KeyRight))
	e.shortcut(key(platform.KeyW))
	if e.doc.Dirty() || e.mode != selectTool {
		t.Fatal("shortcut leaked into edit")
	}
	e.shortcut(key(platform.KeyEscape))
	if !e.play.paused {
		t.Fatal("pause")
	}
	e.shortcut(chord{platform.KeyF1 + 4, false, true})
	if e.play != nil {
		t.Fatal("stop")
	}
}
