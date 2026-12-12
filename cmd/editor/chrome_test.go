package main

import (
	"image"
	"testing"

	"github.com/trogonengine/trogon/contracts/platform"
	"github.com/trogonengine/trogon/contracts/ui"
	"github.com/trogonengine/trogon/core"
)

func TestChromeCommands(t *testing.T) {
	e, _ := newTestEditor(t)
	click := func(b image.Rectangle) {
		t.Helper()
		if b.Empty() {
			t.Fatal("control missing")
		}
		pt := b.Min.Add(b.Max).Div(2)
		for _, kind := range []core.InputKind{core.InputPress, core.InputRelease} {
			e.handle(core.InputEvent{Device: core.DeviceMouse, Kind: kind}, false, float32(pt.X), float32(pt.Y))
		}
	}
	p := e.packet()
	c := p.Controls()
	for i, b := range c.Tools {
		click(b)
		if e.mode != tool(i) {
			t.Fatal("tool", i, e.mode)
		}
	}
	click(c.Fields)
	if e.fields == nil {
		t.Fatal("fields")
	}
	e.shortcut(key(platform.KeyEscape))
	click(c.Palette)
	if e.menu.group != palette {
		t.Fatal("palette", e.menu)
	}
	e.shortcut(key(platform.KeyEscape))
	click(p.VisibilityTarget(1))
	if e.selected != 1 || !e.rows[1].hidden {
		t.Fatal("hide")
	}
	click(p.VisibilityTarget(1))
	if e.rows[1].hidden {
		t.Fatal("show")
	}
	e.selectRow(0, false, false)
	click(c.Light)
	p = e.packet()
	if !p.HasLight || !p.Controls().Light.Empty() {
		t.Fatal("add", e.status)
	}
	e.shortcut(ctrl(platform.KeyZ))
	if e.packet().HasLight {
		t.Fatal("undo")
	}
}

func TestChromeBounds(t *testing.T) {
	e, _ := newTestEditor(t)
	for _, sz := range []image.Point{{800, 600}, {1024, 720}, {1440, 900}, {2160, 1350}} {
		e.width, e.height = sz.X, sz.Y
		for _, dock := range []ui.Dock{{}, {Left: 2000, Right: 2400, Bottom: 2800}} {
			e.dock = dock
			p := e.packet()
			c := p.Controls()
			if c.Play.Empty() || c.Fields.Empty() || c.Rooms.Empty() {
				t.Fatal(sz, dock, c)
			}
			boxes := []image.Rectangle{c.Play, c.Palette, c.Rooms, c.Fields, c.Document, c.Light, p.VisibilityTarget(0), p.Dock.Viewport(sz.X, sz.Y), image.Rect(ui.MenuStart, 0, ui.MenuStart+ui.MenuTab*len(p.Menu.Groups), ui.EditorTop)}
			boxes = append(boxes, c.Tools[:]...)
			for i, b := range boxes {
				if b.Empty() {
					continue
				}
				if !b.In(image.Rectangle{Max: sz}) {
					t.Fatal("outside", sz, b)
				}
				for _, other := range boxes[:i] {
					if b.Overlaps(other) {
						t.Fatal("overlap", sz, b, other)
					}
				}
			}
		}
	}
}
