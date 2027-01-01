package main

import (
	"testing"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/core/contracts/ui"
	widgets "github.com/trogonengine/trogon/editor/ui"
)

func TestDockSplitsAndTabs(t *testing.T) {
	e, _ := newTestEditor(t)
	event := func(kind core.InputKind, x, y int) {
		e.handle(core.InputEvent{Kind: kind, Device: core.DeviceMouse}, false, float32(x), float32(y))
	}
	drag := func(x, y, u, v int) {
		event(core.InputPress, x, y)
		event(core.InputPointer, u, v)
		event(core.InputRelease, u, v)
	}
	drag(238, 300, 315, 300)
	drag(1182, 310, 1110, 310)
	drag(590, 800, 590, 740)
	drag(173, 761, 44, 761)
	l, r, b := e.dock.Sizes(e.width, e.height)
	if l != 315 || r != 330 || b != 160 || !e.dock.SelectionTab || !e.dock.SelectionFirst {
		t.Fatal(e.dock, l, r, b)
	}
	img := widgets.EditorOverlay(e.packet())
	for _, p := range [][3]int{{300, 300, 255}, {325, 300, 0}, {1120, 300, 255}, {700, 750, 255}, {700, 730, 0}} {
		if int(img.RGBAAt(p[0], p[1]).A) != p[2] {
			t.Fatal("panel edge", p)
		}
	}
	drag(180, 760, 180, 760)
	if e.dock.SelectionTab {
		t.Fatal("console not selected")
	}
	before := e.dock
	event(core.InputPress, l, 200)
	event(core.InputPointer, 1300, 200)
	if !e.dock.Valid() || e.dock.Left != 4000 {
		t.Fatal("missing clamp")
	}
	e.shortcut(key(platform.KeyEscape))
	if e.dock != before || e.split.part != 0 {
		t.Fatal("cancel")
	}
	if (ui.Dock{Bottom: -1}).Valid() {
		t.Fatal("accepted invalid ratio")
	}
	if e.doc.Dirty() {
		t.Fatal("layout changed scene")
	}
}
