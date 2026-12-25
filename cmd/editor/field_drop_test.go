package main

import (
	"bytes"
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"

	loader "github.com/trogonengine/trogon/assets"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/core/contracts/ui"
)

func TestInspectorReferenceDrag(t *testing.T) {
	e, root := newTestEditor(t)
	e.root = root
	e.meshes = &meshLibrary{root: root, source: loader.NewMemSource()}
	if err := os.Mkdir(filepath.Join(root, "assets"), 0755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"block.gltf", "crate.material"} {
		item, err := assetCommand(t.Context(), root, "../../assets/rooms/room1/"+name, "", name)
		if err != nil {
			t.Fatal(err)
		}
		e.browser.page.items = append(e.browser.page.items, item)
		e.browser.page.cards = append(e.browser.page.cards, ui.AssetCard{Name: name, Kind: item.Importer})
	}
	e.browser.open = true
	original, err := e.doc.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	clean := func() {
		t.Helper()
		after, err := e.doc.Snapshot()
		if err != nil || e.doc.Dirty() || !bytes.Equal(original, after) {
			t.Fatal("unexpected edit", err, e.status)
		}
	}
	mouse := func(k core.InputKind, at image.Point) {
		e.handle(core.InputEvent{Device: core.DeviceMouse, Kind: k}, false, float32(at.X), float32(at.Y))
	}
	begin := func(card int, field core.FieldID) image.Point {
		t.Helper()
		if e.fields == nil {
			e.shortcut(ctrl(platform.KeyI))
		}
		p := e.fields
		for i, f := range p.rows {
			if f.Component != gfx.MeshInstanceComponentID || f.Schema.ID != field {
				continue
			}
			p.selected = i
			page := e.packet().Fields
			b := page.Bounds(e.width, e.height)
			pt := b.Min.Add(image.Pt(120, ui.FieldTop+page.Selected*ui.EditorRow+12))
			_, _, bottom := e.dock.Sizes(e.width, e.height)
			mouse(core.InputPress, image.Pt(30+card*ui.AssetCardWidth, e.height-bottom+50))
			if p.drop == nil || e.browser.drag != nil || e.mat != nil {
				t.Fatal("card did not start field drag", e.status)
			}
			for j := range 100 {
				mouse(core.InputPointer, pt.Sub(image.Pt(99-j, 0)))
			}
			clean()
			return pt
		}
		t.Fatal("missing reference")
		return image.Point{}
	}

	at := begin(0, 1)
	page := e.packet().Fields
	if page.Rows[page.Selected].Value != "block.gltf" {
		t.Fatal("missing drop preview")
	}
	e.shortcut(key(platform.KeyEscape))
	mouse(core.InputRelease, at)
	clean()
	at = begin(1, 1)
	mouse(core.InputRelease, at)
	if e.fields == nil || !strings.Contains(e.fields.message, "Cannot assign") {
		t.Fatal("wrong type")
	}
	clean()
	at = begin(0, 1)
	mouse(core.InputRelease, image.Pt(1, 1))
	clean()
	for _, ev := range []core.InputEvent{{Kind: core.InputReset}, {Kind: core.InputFocus}} {
		at = begin(0, 1)
		e.handle(ev, false, 0, 0)
		mouse(core.InputRelease, at)
		if e.fields != nil {
			t.Fatal("capture survived cancellation")
		}
		clean()
	}
	at = begin(0, 1)
	mouse(core.InputRelease, at)
	if e.fields != nil || e.doc.Revision() != 1 || e.rows[e.selected].shape != meshID(e.browser.page.items[0]) {
		t.Fatal("mesh drop", e.status)
	}
	e.shortcut(ctrl(platform.KeyZ))
	clean()
	at = begin(1, 2)
	revision := e.doc.Revision()
	mouse(core.InputRelease, at)
	if e.fields != nil || e.doc.Revision() != revision+1 {
		t.Fatal("material drop", e.status)
	}
	e.clickMenu(ui.MenuStart+ui.MenuTab+10, 18)
	m := e.menuPacket()
	e.clickMenu(m.X+12, ui.EditorTop+ui.EditorRow+10)
	clean()
	at = begin(1, 2)
	if _, err := assetCommand(t.Context(), root, "", "crate.material", "moved.material"); err != nil {
		t.Fatal(err)
	}
	mouse(core.InputRelease, at)
	if e.fields == nil || !strings.Contains(e.fields.message, "Asset changed") {
		t.Fatal("stale card")
	}
	clean()
	at = begin(0, 1)
	e.fields.revision++
	mouse(core.InputRelease, at)
	if e.fields != nil || !strings.Contains(e.status, "Scene changed") {
		t.Fatal("stale field", e.status)
	}
	clean()
}
