package main

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/core/contracts/physics"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/core/contracts/ui"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/trogon/core/contracts/world/worldtest"
	"github.com/trogonengine/trogon/editor/browser"
	"github.com/trogonengine/trogon/editor/inspector"
	"github.com/trogonengine/trogon/editor/material"
)

// Run only on an isolated 1440x900 Xvfb display. The capture includes
// the root window. Use GOD3_SCHEMA_CAPTURE_DIR to retain the five PNGs.
func TestInspectorSchemaWindow(t *testing.T) {
	if os.Getenv("GOD3_TEST_SCHEMA_WINDOW") != "1" {
		t.Skip("requires an isolated Xvfb display")
	}
	out := os.Getenv("GOD3_SCHEMA_CAPTURE_DIR")
	if out == "" {
		out = t.TempDir()
	}
	if err := os.MkdirAll(out, 0700); err != nil {
		t.Fatal(err)
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	e := &editor{file: "waterworks.scene", root: t.TempDir(), angle: .43, distance: 13, mode: translate}
	copyWindowProject(t, e.root)
	app, err := e.newApp(slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	if err := app.AddPlugins(arrayPlugin{}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Second)
	defer cancel()
	var failure error
	var after uint64
	var before []byte
	const done = 5
	var card browser.Item
	var target image.Point
	stage := -1
	step := func() error {
		switch stage {
		case -1:
			if err := exec.CommandContext(ctx, "import", "-window", "root", "-depth", "8", filepath.Join(out, "editor.png")).Run(); err != nil {
				return err
			}
			e.layer = nil
		case 0:
			c := app.MustResource[gfx.Device]().Caps()
			t.Logf("%s adapter %s, driver %s", c.Backend, c.Adapter, c.Driver)
			if c.Backend != gfx.BackendVulkan || e.win.FellBack() != nil {
				return fmt.Errorf("expected Vulkan")
			}
			// Seed two meshes before the first edit in this disposable world.
			st, _ := world.StoreOf(e.doc.World())
			count := 0
			for i, row := range e.rows {
				obj, _ := st.Lookup(row.id)
				if !st.Has(obj, gfx.MeshInstanceComponentID) {
					continue
				}
				e.selectRow(i, count > 0, false)
				if _, err := st.Add(obj, physics.ColliderComponentID); err != nil {
					return err
				}
				if _, err := st.Add(obj, worldtest.ArraysComponentID); err != nil {
					return err
				}
				st.Get(obj, physics.ColliderComponentID).(*physics.Collider).Mask = []uint32{3, 5}[count]
				st.Get(obj, gfx.MeshInstanceComponentID).(*gfx.MeshInstance).Color = [4]float32{1, 1, 1, .5}
				count++
				if count == 2 {
					break
				}
			}
			if count != 2 {
				return fmt.Errorf("need two meshes")
			}
			snapshot, err := e.doc.Snapshot()
			if err != nil {
				return err
			}
			before = snapshot
			if err := openWindowField(e, gfx.MeshInstanceComponentID, 3, inspector.ColourLane); err != nil {
				return err
			}
			enterText(e, "#1280FF")
		case 1:
			if err := captureSchemaPanel(ctx, e, filepath.Join(out, "colour.png"), true); err != nil {
				return err
			}
			e.shortcut(key(platform.KeyEnter))
			if err := checkSchemaEdit(e, before, true); err != nil {
				return err
			}
			t.Log("colour.png matched overlay; 48x16 solid/checker swatch; two linear RGBA values applied and undone")
			if err := openWindowField(e, physics.ColliderComponentID, 9, 0); err != nil {
				return err
			}
			e.shortcut(key(platform.KeySpace)) // clear bit 1 on both, leave 2 and 3 mixed
			for range 3 {
				e.shortcut(key(platform.KeyDown))
			}
			e.shortcut(key(platform.KeySpace)) // set bit 4 on both
		case 2:
			if err := captureSchemaPanel(ctx, e, filepath.Join(out, "mask.png"), false); err != nil {
				return err
			}
			e.shortcut(key(platform.KeyHome))
			e.shortcut(key(platform.KeyEnter))
			if err := checkSchemaEdit(e, before, false); err != nil {
				return err
			}
			t.Log("mask.png matched overlay; mixed bits preserved; masks 3,5 changed to 10,12 and undone")
			if err := openWindowField(e, worldtest.ArraysComponentID, 1, 0); err != nil {
				return err
			}
			e.shortcut(key(platform.KeyInsert))
			enterText(e, "30")
			e.shortcut(key(platform.KeyEnter))
			e.shortcut(ctrl(platform.KeyUp))
		case 3:
			if err := captureSchemaPanel(ctx, e, filepath.Join(out, "array.png"), false); err != nil {
				return err
			}
			e.shortcut(key(platform.KeyHome))
			e.shortcut(key(platform.KeyEnter))
			if e.fields != nil || !e.doc.Dirty() || len(e.selectedIDs()) != 2 {
				return fmt.Errorf("array edit not applied")
			}
			st, _ := world.StoreOf(e.doc.World())
			for _, id := range e.selectedIDs() {
				obj, _ := st.Lookup(id)
				a := st.Get(obj, worldtest.ArraysComponentID).(*worldtest.Arrays)[0]
				if a.Len() != 3 || a.At(0).Uint() != 10 || a.At(1).Uint() != 30 || a.At(2).Uint() != 20 {
					return fmt.Errorf("wrong reorder for %s", id)
				}
			}
			e.shortcut(ctrl(platform.KeyZ))
			got, err := e.doc.Snapshot()
			if err != nil || e.doc.Dirty() || !bytes.Equal(before, got) {
				return fmt.Errorf("array undo did not restore scene: %v", err)
			}
			t.Log("array.png matched overlay; two lists edited from [10,20] to [10,30,20] and undone")
			if err := os.MkdirAll(filepath.Join(e.root, "assets"), 0755); err != nil {
				return err
			}
			card, err = assetCommand(ctx, e.root, "../../assets/rooms/room1/crate.material", "", "Crate.material")
			if err != nil {
				return err
			}
			e.browser.open = true
			e.browser.page.items = []browser.Item{card}
			e.browser.page.cards = []ui.AssetCard{{Name: card.Path, Kind: card.Importer}}
			e.shortcut(ctrl(platform.KeyI))
			if e.fields == nil {
				return fmt.Errorf("cannot reopen fields")
			}
			for i, f := range e.fields.rows {
				if f.Component == gfx.MeshInstanceComponentID && f.Schema.ID == 2 {
					e.fields.selected = i
					break
				}
			}
			page := e.fields.packet(e.width, e.height)
			target = page.Bounds(e.width, e.height).Min.Add(image.Pt(140, ui.FieldTop+page.Selected*ui.EditorRow+10))
			_, _, bottom := e.dock.Sizes(e.width, e.height)
			e.handle(core.InputEvent{Device: core.DeviceMouse, Kind: core.InputPress}, false, 30, float32(e.height-bottom+50))
			e.handle(core.InputEvent{Device: core.DeviceMouse, Kind: core.InputPointer}, false, float32(target.X), float32(target.Y))
			if e.fields == nil || e.fields.drop == nil || e.fields.drop.hover < 0 {
				return fmt.Errorf("card missed material field")
			}
		case 4:
			if err := captureSchemaPanel(ctx, e, filepath.Join(out, "reference.png"), false); err != nil {
				return err
			}
			e.handle(core.InputEvent{Device: core.DeviceMouse, Kind: core.InputRelease}, false, float32(target.X), float32(target.Y))
			if e.fields != nil || !e.doc.Dirty() || len(e.selectedIDs()) != 2 {
				return fmt.Errorf("material drop did not edit both objects")
			}
			st, _ := world.StoreOf(e.doc.World())
			for _, id := range e.selectedIDs() {
				obj, _ := st.Lookup(id)
				if st.Get(obj, gfx.MeshInstanceComponentID).(*gfx.MeshInstance).Material != card.ID.UUID() {
					return fmt.Errorf("incorrect material on %s", id)
				}
			}
			e.shortcut(ctrl(platform.KeyZ))
			got, err := e.doc.Snapshot()
			if err != nil || e.doc.Dirty() || !bytes.Equal(before, got) {
				return fmt.Errorf("material undo: %v", err)
			}
			t.Log("reference.png matched overlay; both material assignments undone in one step")
		}
		return nil
	}
	err = app.AddSystem(core.Update, core.System{Name: "test.schema", After: []string{"editor.dispatch"}, Run: func(*core.SystemCtx) {
		images := e.win.Stats().Images
		if images <= after || e.layer == nil || failure != nil || stage >= done {
			return
		}
		if err := app.Post(func() {
			after = images
			// Let the first mesh uploads and material pipelines settle.
			if stage < 0 && images < 8 {
				e.layer = nil
				return
			}
			failure = step()
			if failure == nil {
				t.Logf("stage %d image %d, output %s", stage, images, out)
				stage++
			}
			if failure != nil || stage == done {
				app.RequestQuit()
			}
		}); err != nil {
			failure = err
			app.RequestQuit()
		}
	}})
	if err != nil {
		t.Fatal(err)
	}
	err = e.win.Drive(ctx, app)
	if err != nil || failure != nil || e.err != nil || stage != done {
		t.Errorf("stage %d: drive=%v editor=%v check=%v status=%s", stage, err, e.err, failure, e.status)
	}
}

func openWindowField(e *editor, component core.ComponentID, field core.FieldID, lane int) error {
	e.shortcut(ctrl(platform.KeyI))
	if e.fields != nil {
		for i, f := range e.fields.rows {
			if f.Component == component && f.Schema.ID == field && f.Lane == lane {
				for range i {
					e.shortcut(key(platform.KeyDown))
				}
				e.shortcut(key(platform.KeyEnter))
				return nil
			}
		}
	}
	return fmt.Errorf("missing component %d field %d", component, field)
}

func checkSchemaEdit(e *editor, before []byte, colour bool) error {
	if e.fields != nil || !e.doc.Dirty() || len(e.selectedIDs()) != 2 {
		return fmt.Errorf("edit did not commit both entities")
	}
	st, _ := world.StoreOf(e.doc.World())
	for i, id := range e.selectedIDs() {
		obj, _ := st.Lookup(id)
		if colour {
			got := st.Get(obj, gfx.MeshInstanceComponentID).(*gfx.MeshInstance).Color
			if got != ([4]float32{material.Linear(18), material.Linear(128), 1, .5}) {
				return fmt.Errorf("colour %v", got)
			}
		} else if got := st.Get(obj, physics.ColliderComponentID).(*physics.Collider).Mask; got != []uint32{10, 12}[i] {
			return fmt.Errorf("entity %d mask %d", i, got)
		}
	}
	e.shortcut(ctrl(platform.KeyZ))
	got, err := e.doc.Snapshot()
	if err != nil || e.doc.Dirty() || !bytes.Equal(before, got) {
		return fmt.Errorf("undo did not restore the original scene: %v", err)
	}
	return nil
}

func captureSchemaPanel(ctx context.Context, e *editor, path string, colour bool) error {
	if e.fields == nil || e.layer == nil || e.doc.Dirty() {
		return fmt.Errorf("missing uncommitted picker")
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	data, err := exec.CommandContext(ctx, "import", "-window", "root", "-depth", "8", "png:-").Output()
	if err != nil {
		return err
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		return err
	}
	screen, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return err
	}
	if screen.Bounds() != image.Rect(0, 0, 1440, 900) || screen.Bounds() != e.layer.Bounds() {
		return fmt.Errorf("unexpected X11 %v overlay %v", screen.Bounds(), e.layer.Bounds())
	}
	rect := e.fields.packet(e.width, e.height).Bounds(e.width, e.height)
	got := image.NewRGBA(rect)
	draw.Draw(got, rect, screen, rect.Min, draw.Src)
	for y := rect.Min.Y; y < rect.Max.Y; y++ {
		for x := rect.Min.X; x < rect.Max.X; x++ {
			if a, b := got.RGBAAt(x, y), e.layer.RGBAAt(x, y); a != b {
				return fmt.Errorf("%s pixel %d,%d got %v want %v", path, x, y, a, b)
			}
		}
	}
	panel := e.fields.packet(e.width, e.height)
	if d := e.fields.drop; d != nil {
		if panel.Rows[panel.Selected].Value != d.item.Path {
			return fmt.Errorf("missing reference preview")
		}
		return nil
	}
	if e.fields.array != nil {
		if len(panel.Rows) != 5 || panel.Selected != 2 || panel.Rows[1].Value != "10" || panel.Rows[2].Value != "30" || panel.Rows[3].Value != "20" {
			return fmt.Errorf("unexpected list panel %+v", panel)
		}
		return nil
	}
	if !colour {
		for i, want := range []string{"[ ]", "[-]", "[-]", "[x]"} {
			if len(panel.Rows) <= i+1 || panel.Rows[i+1].Value != want {
				return fmt.Errorf("mask row %d want %s", i+1, want)
			}
		}
		return nil
	}
	line := panel.Rows[panel.Selected]
	if !line.HasSwatch || line.Swatch != ([4]byte{18, 128, 255, 128}) {
		return fmt.Errorf("swatch %v", line)
	}
	x := rect.Max.X - 68
	y := rect.Min.Y + ui.FieldTop + panel.Selected*ui.EditorRow + (ui.EditorRow-16)/2
	for dy := -1; dy <= 16; dy++ {
		for dx := -1; dx <= 48; dx++ {
			c := got.RGBAAt(x+dx, y+dy)
			want := color.RGBA{18, 128, 255, 255}
			if dx < 0 || dy < 0 || dx >= 48 || dy >= 16 {
				if c != got.RGBAAt(x-2, y) {
					return fmt.Errorf("unexpected swatch border at %d,%d", dx, dy)
				}
				continue
			}
			if dx >= 24 {
				shade := uint8(96)
				if (dx/4+dy/4)%2 == 1 {
					shade = 192
				}
				want = color.RGBA{9 + shade/2, 64 + shade/2, 128 + shade/2, 255}
			}
			if c != want {
				return fmt.Errorf("swatch %d,%d got %v want %v", dx, dy, c, want)
			}
		}
	}
	return nil
}
