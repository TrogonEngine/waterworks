package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/core/contracts/ui"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/trogon/editor/material"
	widgets "github.com/trogonengine/trogon/editor/ui"
)

func TestMaterialPicker(t *testing.T) {
	e, root := newTestEditor(t)
	e.root = root
	dir := filepath.Join(root, "assets")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"crate.material", "crate.material.meta"} {
		b, err := os.ReadFile(filepath.Join("../../assets/rooms/room1", file))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, file), b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	e.shortcut(ctrl(platform.KeyM))
	if e.mat == nil {
		t.Fatal(e.status)
	}
	x := e.width - ui.MaterialWidth
	mouse := func(k core.InputKind, u, v int) {
		e.handle(core.InputEvent{Kind: k, Device: core.DeviceMouse}, false, float32(u), float32(v))
	}
	mouse(core.InputPress, x+70, ui.MaterialHex+12)
	mouse(core.InputRelease, x+70, ui.MaterialHex+12)
	for _, k := range []uint16{platform.KeyF, platform.KeyF, platform.Key8, platform.Key0, platform.Key0, platform.Key0, platform.KeyEnter} {
		e.shortcut(key(k))
	}
	if p := e.packet().Material; p.Hex != "FF8000" || !p.Dirty {
		t.Fatal(p)
	}
	v, _ := world.StoreOf(e.view)
	n := 0
	for _, r := range e.rows {
		if r.name == "crate" || r.name == "door north" {
			m := v.Get(r.proxy, gfx.MeshInstanceComponentID).(*gfx.MeshInstance)
			if m.Color[1] != material.Linear(128) {
				t.Fatal("missing shared preview", r.name, m.Color)
			}
			n++
		}
	}
	if n != 2 {
		t.Fatal(n)
	}
	img := widgets.EditorOverlay(e.packet())
	if c := img.RGBAAt(e.width-55, ui.MaterialHex+14); c.R != 255 || c.G != 128 || c.B != 0 {
		t.Fatal("swatch", c)
	}
	mouse(core.InputPress, x+72, ui.MaterialSlider+10)
	mouse(core.InputPointer, x+85, ui.MaterialSlider+10)
	mouse(core.InputRelease, x+48, ui.MaterialSlider+10)
	if e.packet().Material.Hex != "008000" {
		t.Fatal(e.packet().Material.Hex)
	}
	e.shortcut(ctrl(platform.KeyZ))
	if e.packet().Material.Hex != "FF8000" {
		t.Fatal("slider undo")
	}
	for range 6 {
		e.shortcut(key(platform.KeyUp))
	}
	e.shortcut(key(platform.KeyEscape))
	if e.mat == nil {
		t.Fatal("lost edits")
	}
	e.shortcut(ctrl(platform.KeyS))
	e.shortcut(key(platform.KeyEscape))
	e.materials = nil
	e.loadMaterials()
	e.refresh()
	if got := v.Get(e.rows[e.selected].proxy, gfx.MeshInstanceComponentID).(*gfx.MeshInstance).Color[0]; got != 2.5 {
		t.Fatal("saved preview lost", got)
	}
	if e.mat != nil || e.doc.Dirty() {
		t.Fatal(e.status)
	}
	e.shortcut(ctrl(platform.KeyM))
	if p := e.packet().Material; p.Emission != ([3]float32{1.5, 1.5, 1.5}) || p.Hex != "FF8000" || p.Dirty {
		t.Fatal(p)
	}
}
