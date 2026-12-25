package main

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	loader "github.com/trogonengine/trogon/assets"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/trogon/editor/browser"
	"github.com/trogonengine/trogon/editor/document"
)

func TestAssetTab(t *testing.T) {
	e, root := newTestEditor(t)
	e.root = root
	defer e.browser.close()
	dir := filepath.Join(root, "assets")
	if err := os.Mkdir(dir, 0755); err != nil {
		t.Fatal(err)
	}
	item, err := assetCommand(t.Context(), root, "../../assets/rooms/room1/crate.material", "", "crate.material")
	if err != nil {
		t.Fatal(err)
	}
	moved, err := assetCommand(t.Context(), root, "", item.Path, "Crate.material")
	if err != nil || moved.ID != item.ID {
		t.Fatal(moved, err)
	}
	if !e.dockInput(core.InputPress, 300, 817) {
		t.Fatal("asset tab missed")
	}
	deadline := time.Now().Add(5 * time.Second)
	for e.browser.done != nil && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
		e.pollAssets()
	}
	packet := e.packet()
	if !packet.Browsing || len(packet.Assets) != 1 || packet.Assets[0].Image == nil {
		t.Fatal(packet.AssetStatus)
	}
	if !e.dockInput(core.InputPress, 60, 858) || e.mat == nil || e.mat.id != item.ID {
		t.Fatal(e.browser.page.status)
	}
}

func TestAssetRootConfined(t *testing.T) {
	project := t.TempDir()
	if err := os.Symlink(t.TempDir(), filepath.Join(project, "assets")); err != nil {
		t.Skip(err)
	}
	if r, err := assetRoot(project); err == nil {
		r.Close()
		t.Fatal("external asset root allowed")
	}
}

func TestDragMesh(t *testing.T) {
	e, root := newTestEditor(t)
	e.root = root
	e.meshes = &meshLibrary{root: root, source: loader.NewMemSource()}
	if err := os.Mkdir(filepath.Join(root, "assets"), 0755); err != nil {
		t.Fatal(err)
	}
	item, err := assetCommand(t.Context(), root, "../../assets/rooms/room1/block.gltf", "", "Block.gltf")
	if err != nil {
		t.Fatal(err)
	}
	e.browser.open = true
	e.browser.page.items = []browser.Item{item}
	n := len(e.rows)
	mouse := func(kind core.InputKind, x, y float32) {
		e.handle(core.InputEvent{Device: core.DeviceMouse, Kind: kind}, false, x, y)
	}
	begin := func() {
		mouse(core.InputPress, 60, 858)
		if e.browser.drag == nil {
			t.Fatal("no drag", e.status)
		}
		mouse(core.InputPointer, 720, 450)
	}
	for _, ev := range []core.InputEvent{{Kind: core.InputReset}, {Kind: core.InputFocus}, {Device: core.DeviceKeyboard, Kind: core.InputPress, Code: platform.KeyEscape}, {Device: core.DeviceMouse, Kind: core.InputRelease}} {
		begin()
		e.handle(ev, false, 60, 858)
		mouse(core.InputRelease, 720, 450)
		if e.browser.drag != nil || len(e.rows) != n || e.doc.Dirty() {
			t.Fatal("cancelled drop edited scene", ev)
		}
	}
	begin()
	meta := filepath.Join(root, "assets", item.Path+".meta")
	if err := os.Rename(meta, meta+".old"); err != nil {
		t.Fatal(err)
	}
	mouse(core.InputRelease, 720, 450)
	if e.doc.Dirty() || len(e.rows) != n {
		t.Fatal("missing sidecar allowed")
	}
	if err := os.Rename(meta+".old", meta); err != nil {
		t.Fatal(err)
	}
	begin()
	mouse(core.InputRelease, 720, 450)
	row := e.rows[e.selected]
	if len(e.rows) != n+1 || row.name != "Block.gltf" || !row.imported || row.shape != meshID(item) || e.position()[1] != .5 {
		t.Fatal(row, e.status, e.position())
	}
	id := row.id
	e.shortcut(ctrl(platform.KeyZ))
	if len(e.rows) != n {
		t.Fatal("undo", e.status)
	}
	e.shortcut(ctrl(platform.KeyY))
	if len(e.rows) != n+1 {
		t.Fatal("redo", e.status)
	}
	if err = e.doc.Save(); err != nil {
		t.Fatal(err)
	}
	if err = e.doc.Close(); err != nil {
		t.Fatal(err)
	}
	d, err := document.Open(e.view.App(), root, e.file, false)
	if err != nil {
		t.Fatal(err)
	}
	st, _ := world.StoreOf(d.World())
	obj, ok := st.Lookup(id)
	if !ok || st.Get(obj, gfx.MeshInstanceComponentID).(*gfx.MeshInstance).Mesh != meshID(item) {
		t.Fatal("missing mesh after reopening")
	}
	library := meshLibrary{root: root, source: loader.NewMemSource()}
	if _, ok := library.resolve(meshID(item)); !ok {
		t.Fatal("mesh missing from reopened preview")
	}
}

func TestRepairFromFileMenu(t *testing.T) {
	e, root := newTestEditor(t)
	e.root = root
	defer e.browser.close()
	dir := filepath.Join(root, "assets")
	if err := os.Mkdir(dir, 0755); err != nil {
		t.Fatal(err)
	}
	item, err := assetCommand(t.Context(), root, "../../assets/rooms/room1/crate.material", "", "old.material")
	if err != nil {
		t.Fatal(err)
	}
	wait := func() {
		deadline := time.Now().Add(5 * time.Second)
		for e.browser.done != nil && time.Now().Before(deadline) {
			time.Sleep(time.Millisecond)
			e.pollAssets()
		}
		if e.browser.done != nil {
			t.Fatal("index stalled")
		}
	}
	e.showAssets(0)
	wait()
	if err = os.Rename(filepath.Join(dir, item.Path), filepath.Join(dir, "moved.material")); err != nil {
		t.Fatal(err)
	}
	e.showAssets(0)
	wait()
	e.shortcut(chord{platform.KeyM, true, true})
	wait()
	got := e.browser.page.items
	if len(got) != 1 || got[0].Path != "moved.material" || got[0].ID != item.ID {
		t.Fatal(e.status, got)
	}
}

func TestKeepPlayDrop(t *testing.T) {
	e := playEditor(t)
	e.meshes = &meshLibrary{root: e.root, source: loader.NewMemSource()}
	if err := os.Mkdir(filepath.Join(e.root, "assets"), 0755); err != nil {
		t.Fatal(err)
	}
	item, err := assetCommand(t.Context(), e.root, "../../assets/rooms/room1/block.gltf", "", "Block.gltf")
	if err != nil {
		t.Fatal(err)
	}
	n := len(e.rows)
	for _, keep := range []bool{false, true} {
		if err := e.startPlay(); err != nil {
			t.Fatal(err)
		}
		e.shortcut(key(platform.KeyF1 + 7))
		e.browser.drag = &item
		e.finishDrop(720, 450)
		if len(e.play.selected) != 1 || e.doc.Dirty() {
			t.Fatal(e.status)
		}
		old := e.play.selected[0]
		if keep {
			e.shortcut(ctrl(platform.KeyK))
		}
		if err := e.stopPlay(); err != nil {
			t.Fatal(err)
		}
		if !keep {
			if e.doc.Dirty() || len(e.rows) != n {
				t.Fatal("play drop escaped")
			}
		} else if len(e.rows) != n+1 || !e.doc.Dirty() || e.rows[e.selected].id == old || e.rows[e.selected].shape != meshID(item) {
			t.Fatal(e.status)
		}
	}
}

func TestAssetTabOffPageTexture(t *testing.T) {
	e, project := newTestEditor(t)
	e.root = project
	e.width = 296 // one asset per page
	defer e.browser.close()
	if err := os.Mkdir(filepath.Join(project, "assets"), 0755); err != nil {
		t.Fatal(err)
	}
	root, err := assetRoot(project)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	pixel := image.NewRGBA(image.Rect(0, 0, 1, 1))
	pixel.SetRGBA(0, 0, color.RGBA{G: 255, A: 255})
	var data bytes.Buffer
	if err := png.Encode(&data, pixel); err != nil {
		t.Fatal(err)
	}
	tex, err := browser.Import(t.Context(), root, "z.png", data.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	source := fmt.Appendf(nil, `{"schema_version":1,"textures":{"base_color":{"texture":"%s"}}}`, tex.ID)
	if _, err := browser.Import(t.Context(), root, "a.material", source); err != nil {
		t.Fatal(err)
	}
	e.showAssets(0)
	deadline := time.Now().Add(5 * time.Second)
	for e.browser.done != nil && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
		e.pollAssets()
	}
	packet := e.packet()
	if !packet.MoreAssets || len(packet.Assets) != 1 || packet.Assets[0].Image == nil {
		t.Fatal(packet.AssetStatus)
	}
	img := packet.Assets[0].Image
	if c := img.RGBAAt(24, 24); c.G < 120 || c.R != 0 || c.B != 0 || img.RGBAAt(0, 0).A != 0 {
		t.Fatalf("expected a green sphere, got %v", c)
	}
}
