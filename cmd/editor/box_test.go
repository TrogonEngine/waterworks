package main

import (
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/core/contracts/world"
	widgets "github.com/trogonengine/trogon/editor/ui"
	"testing"
)

func TestBoxSelection(t *testing.T) {
	e, _ := newTestEditor(t)
	e.shift = true
	mouse := func(kind core.InputKind, x, y float32) {
		e.handle(core.InputEvent{Kind: kind, Device: core.DeviceMouse}, false, x, y)
	}
	mouse(core.InputPress, 1030, 610)
	mouse(core.InputPointer, 320, 120)
	if e.box == nil || e.box.bounds.Empty() {
		t.Fatal("missing marquee")
	}
	img := widgets.EditorOverlay(e.packet())
	if img.RGBAAt(320, 120).A != 255 || img.RGBAAt(700, 400).A == 0 {
		t.Fatal("missing outline or fill")
	}
	e.shortcut(key(platform.KeyEscape))
	if e.box != nil || len(e.extra) != 0 {
		t.Fatal("cancelled drag changed selection")
	}
	st, _ := world.StoreOf(e.doc.World())
	for i, r := range e.rows {
		switch r.name {
		case "floor":
			e.rows[i].hidden = true
		case "crate", "room1":
			obj, _ := st.Lookup(r.id)
			value, err := st.Add(obj, world.EditorInfoComponentID)
			if err != nil {
				t.Fatal(err)
			}
			info := value.(*world.EditorInfo)
			info.Locked = r.name == "crate"
			info.Hidden = !info.Locked
		}
	}
	mouse(core.InputPress, 1030, 610)
	mouse(core.InputPointer, 320, 120)
	mouse(core.InputRelease, 320, 120)
	if e.box != nil || len(e.extra) == 0 {
		t.Fatal("no range", e.status)
	}
	lamp := false
	for i, r := range e.rows {
		if !e.marked(i) {
			continue
		}
		switch r.name {
		case "floor", "crate", "room1":
			t.Fatal("selected hidden or locked", r.name)
		case "lamp":
			lamp = true
		}
	}
	if !lamp {
		t.Fatal("missing non-mesh lamp")
	}
	if e.pick(593, 470) && e.rows[e.selected].name == "crate" {
		t.Fatal("ray selected locked crate")
	}
}
