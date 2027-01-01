package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/assets"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/core/contracts/ui"
	"github.com/trogonengine/trogon/editor/browser"
	widgets "github.com/trogonengine/trogon/editor/ui"
)

func materialSphereFixture(t *testing.T) (*editor, *os.Root, browser.Item, browser.Item) {
	t.Helper()
	e, project := newTestEditor(t)
	e.root = project
	t.Cleanup(func() { e.browser.close() })
	if err := os.Mkdir(filepath.Join(project, "assets"), 0755); err != nil {
		t.Fatal(err)
	}
	root, err := assetRoot(project)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	tex, err := browser.Import(t.Context(), root, "tile.png", spherePNG(t, color.RGBA{G: 255, A: 255}))
	if err != nil {
		t.Fatal(err)
	}
	item, err := browser.Import(t.Context(), root, "tile.material", []byte(`{"schema_version":1,"metallic":0,"roughness":0.4}`))
	if err != nil {
		t.Fatal(err)
	}
	if err = e.editMaterial(item.ID); err != nil {
		t.Fatal(err)
	}
	return e, root, tex, item
}

func spherePNG(t *testing.T, c color.RGBA) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	img.SetRGBA(0, 0, c)
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func settleSphere(t *testing.T, e *editor) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		e.pollAssets()
		if e.browser.sphere == nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("preview timeout")
		}
		time.Sleep(time.Millisecond)
	}
}

func TestMaterialInspectorSphere(t *testing.T) {
	e, root, tex, item := materialSphereFixture(t)
	preview := func() *image.RGBA {
		t.Helper()
		settleSphere(t, e)
		p := e.packet().Material
		if p.Preview == nil || p.PreviewFailed {
			t.Fatal("no preview", p)
		}
		return p.Preview
	}
	original := preview()
	red := func(img *image.RGBA) byte { return img.RGBAAt(24, 24).R }
	x := e.width - ui.MaterialWidth
	e.materialPointer(core.InputPress, x+48, ui.MaterialSlider+10)
	if red(preview()) >= red(original) || e.mat.doc.Dirty() {
		t.Fatal("drag did not preview uncommitted tint")
	}
	for i := 1; i <= 12; i++ {
		e.materialPointer(core.InputPointer, x+48+i*10, ui.MaterialSlider+10)
		if e.browser.sphere == nil {
			t.Fatal("drag sample delayed until next tick")
		}
	}
	if c := red(preview()); c < 80 || c > 150 {
		t.Fatal("latest drag preview missing", c)
	}
	e.materialPointer(core.InputRelease, x+168, ui.MaterialSlider+10)
	e.shortcut(ctrl(platform.KeyZ))
	if !bytes.Equal(original.Pix, preview().Pix) {
		t.Fatal("undo did not restore original sphere")
	}
	e.shortcut(key(platform.KeyEnter))
	green := preview()
	if c := green.RGBAAt(24, 24); c.G < 180 || c.R > 10 || c.B > 10 {
		t.Fatal("texture absent", c)
	}
	layer := widgets.EditorOverlay(e.packet())
	if got := layer.RGBAAt(e.width-44, ui.MaterialHex-34); got != green.RGBAAt(24, 24) {
		t.Fatal("sphere not painted", got)
	}
	e.layer = layer
	e.shortcut(ctrl(platform.KeyZ))
	e.pollAssets() // previous frame can complete after redo
	e.shortcut(ctrl(platform.KeyY))
	if !bytes.Equal(preview().Pix, green.Pix) {
		t.Fatal("stale result after undo and redo")
	}
	if err := root.WriteFile(tex.Path, spherePNG(t, color.RGBA{B: 255, A: 255}), 0600); err != nil {
		t.Fatal(err)
	}
	revision := e.mat.doc.Session().Revision()
	e.shortcut(ctrl(platform.KeyR))
	e.layer = layer
	blue := preview()
	if blue.RGBAAt(24, 24).B < 180 || green.RGBAAt(24, 24).B > 10 || e.layer != nil || revision != e.mat.doc.Session().Revision() {
		t.Fatal("refresh mutated history, lost frame or reused old pixels")
	}
	e.layer = layer
	if n := testing.AllocsPerRun(500, func() { e.pollAssets() }); n != 0 || e.layer != layer || e.browser.sphere != nil {
		t.Fatal("idle redraw or allocation", n)
	}
	if err := root.Remove(tex.Path); err != nil {
		t.Fatal(err)
	}
	e.shortcut(ctrl(platform.KeyR))
	settleSphere(t, e)
	if p := e.packet().Material; p.Preview != blue || !p.PreviewFailed {
		t.Fatal("missing texture not reported alongside the last good preview")
	}
	e.shortcut(ctrl(platform.KeyBackspace))
	if err := e.editMaterial(item.ID); err != nil {
		t.Fatal(err)
	}
	e.pollAssets()
	e.shortcut(key(platform.KeyEscape))
	e.layer = layer
	settleSphere(t, e)
	if e.mat != nil || e.layer != layer {
		t.Fatal("published result after close")
	}
}

func TestMaterialReloadCancelRetry(t *testing.T) {
	e, root, tex, item := materialSphereFixture(t)
	e.shortcut(key(platform.KeyEnter))
	settleSphere(t, e)
	m := e.mat
	before, revision := m.sphere, m.doc.Session().Revision()
	paths := slices.Clone(m.textures)
	blue := spherePNG(t, color.RGBA{B: 255, A: 255})
	if err := root.WriteFile(tex.Path, blue, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := browser.Import(t.Context(), root, "another.png", blue); err != nil {
		t.Fatal(err)
	}
	assertOriginal := func() {
		t.Helper()
		if e.mat != m || m.sphere != before || m.packet().Preview != before.image ||
			!slices.Equal(paths, m.textures) || m.index != 0 || !m.doc.Dirty() ||
			revision != m.doc.Session().Revision() || m.id != item.ID {
			t.Fatal("reload changed the active preview, catalog or unsaved document")
		}
	}
	for _, stage := range []string{"queued", "dispatched", "finished"} {
		e.shortcut(ctrl(platform.KeyR))
		assertOriginal()
		if !strings.Contains(e.status, "Esc") {
			t.Fatal("no cancellation hint", e.status)
		}
		if stage != "queued" {
			e.pollAssets()
			if e.browser.sphere == nil {
				t.Fatal("no background reload")
			}
		}
		if stage == "finished" {
			// Hold publication until the user has cancelled an already
			// successful render. Context cancellation alone cannot stop it.
			select {
			case result := <-e.browser.sphere:
				if result.err != nil || result.image == nil || len(result.textures) != 2 {
					t.Fatal("incomplete result", result.err)
				}
				e.browser.sphere <- result
			case <-time.After(3 * time.Second):
				t.Fatal("reload did not finish")
			}
		}
		e.shortcut(key(platform.KeyEscape))
		settleSphere(t, e)
		assertOriginal()
		if !strings.Contains(e.status, "Ctrl+R") || m.reload != nil {
			t.Fatal("reload not cancelled", stage, e.status)
		}
	}
	e.shortcut(ctrl(platform.KeyR))
	settleSphere(t, e)
	if p := m.packet(); p.Preview == nil || p.Preview.RGBAAt(24, 24).B < 180 ||
		p.Texture != tex.Path || len(m.textures) != 2 || m.index != 1 ||
		m.doc.Values().Textures[assets.SlotBaseColor].Texture != tex.ID ||
		m.doc.Session().Revision() != revision || !m.doc.Dirty() {
		t.Fatal("retry lost preview, selected dependency or edit state", e.status)
	}

	// The saved source now uses the same dependency. Exercise the material
	// importer, not only the unsaved inspector's map sampler.
	e.shortcut(ctrl(platform.KeyS))
	if m.doc.Dirty() {
		t.Fatal("material save failed", e.status)
	}
	before = m.sphere
	revision = m.doc.Session().Revision()
	source, err := root.ReadFile(item.Path)
	if err != nil {
		t.Fatal(err)
	}
	if err := root.WriteFile(tex.Path, []byte("broken texture"), 0600); err != nil {
		t.Fatal(err)
	}
	e.shortcut(ctrl(platform.KeyR))
	settleSphere(t, e)
	if !m.packet().PreviewFailed || m.sphere != before || len(m.textures) != 2 || !strings.Contains(e.status, "Ctrl+R") {
		t.Fatal("failed reload published partial state", e.status)
	}
	layer := widgets.EditorOverlay(e.packet())
	if got := layer.RGBAAt(e.width-44, ui.MaterialHex-34); got != before.image.RGBAAt(24, 24) {
		t.Fatal("failed reload hid the last working preview", got)
	}
	if err := root.WriteFile(tex.Path, spherePNG(t, color.RGBA{G: 255, A: 255}), 0600); err != nil {
		t.Fatal(err)
	}
	e.shortcut(ctrl(platform.KeyR))
	e.pollAssets()
	e.shortcut(ctrl(platform.KeyR)) // supersede an in-flight retry
	settleSphere(t, e)
	if p := m.packet(); p.PreviewFailed || p.Preview == nil || p.Preview.RGBAAt(24, 24).G < 180 ||
		p.Texture != tex.Path || m.doc.Dirty() || m.doc.Session().Revision() != revision {
		t.Fatal("saved material did not recover", e.status)
	}
	if got, err := root.ReadFile(item.Path); err != nil || !bytes.Equal(got, source) {
		t.Fatal("source rewritten", err)
	}
	items, err := browser.List(root)
	if err != nil || len(items) != 3 || !slices.Contains(items, item) || !slices.Contains(items, tex) {
		t.Fatal("unexpected GUIDs after retry", items, err)
	}
	e.shortcut(key(platform.KeyEscape))
	if e.mat != nil {
		t.Fatal("Esc did not close the clean material after retry")
	}
}

func TestMaterialReloadBeforeFirstPreview(t *testing.T) {
	e, root, _, item := materialSphereFixture(t)
	// The editor has a valid snapshot but the on-disk source changed since
	// open. The staged import must not replace or suppress the first preview.
	if err := root.WriteFile(item.Path, []byte(`{"schema_version":1,"base_color":[1,0,0,1]}`), 0600); err != nil {
		t.Fatal(err)
	}
	e.shortcut(ctrl(platform.KeyR))
	settleSphere(t, e)
	p := e.mat.packet()
	if !p.PreviewFailed || p.Preview == nil || p.Preview.RGBAAt(24, 24).G < 100 || !strings.Contains(e.status, "changed on disk") {
		t.Fatal("failed refresh suppressed or replaced first preview", e.status)
	}
	e.shortcut(key(platform.KeyEscape))
}

func TestMaterialReloadSupersededByEdit(t *testing.T) {
	e, root, _, _ := materialSphereFixture(t)
	settleSphere(t, e)
	if _, err := browser.Import(t.Context(), root, "new.png", spherePNG(t, color.RGBA{A: 255})); err != nil {
		t.Fatal(err)
	}
	e.shortcut(ctrl(platform.KeyR))
	e.pollAssets()
	e.shortcut(key(platform.KeyEnter))
	settleSphere(t, e)
	m := e.mat
	p := m.packet()
	if !m.doc.Dirty() || m.reload != nil || len(m.textures) != 1 || p.PreviewFailed || p.Preview == nil || p.Preview.RGBAAt(24, 24).R > 10 {
		t.Fatal("stale reload displaced a newer texture edit", e.status)
	}
	e.shortcut(ctrl(platform.KeyBackspace))
}

// An external importer may be interrupted between moving the old sidecar
// and installing its replacement. Never repair that gap with a fresh GUID.
func TestMaterialReloadInterruptedMetadata(t *testing.T) {
	e, root, tex, item := materialSphereFixture(t)
	e.shortcut(key(platform.KeyEnter))
	settleSphere(t, e)
	e.shortcut(ctrl(platform.KeyS))
	m := e.mat
	before, rev := m.packet().Preview, m.doc.Session().Revision()
	if before == nil || m.doc.Dirty() || m.doc.Values().Textures[assets.SlotBaseColor].Texture != tex.ID {
		t.Fatal("material not bound to saved texture", e.status)
	}
	if err := root.WriteFile(tex.Path, spherePNG(t, color.RGBA{B: 255, A: 255}), 0600); err != nil {
		t.Fatal(err)
	}
	for _, asset := range []browser.Item{item, tex} {
		side := asset.Path + ".meta"
		if err := root.Rename(side, side+".pending"); err != nil {
			t.Fatal(err)
		}
		e.shortcut(ctrl(platform.KeyR))
		settleSphere(t, e)
		p := m.packet()
		if !p.PreviewFailed || p.Preview != before || p.Texture != tex.Path || m.id != item.ID || m.doc.Session().Revision() != rev {
			t.Fatal("interrupted metadata replacement changed the active asset", side, e.status)
		}
		if _, err := root.Stat(side); !os.IsNotExist(err) {
			t.Fatal("reload recreated source metadata", side, err)
		}
		if err := root.Rename(side+".pending", side); err != nil {
			t.Fatal(err)
		}
	}
	e.shortcut(ctrl(platform.KeyR))
	settleSphere(t, e)
	p := m.packet()
	items, err := browser.List(root)
	if err != nil || len(items) != 2 || !slices.Contains(items, item) || !slices.Contains(items, tex) ||
		p.PreviewFailed || p.Preview == nil || p.Preview.RGBAAt(24, 24).B < 180 || p.Texture != tex.Path ||
		m.doc.Values().Textures[assets.SlotBaseColor].Texture != tex.ID || m.doc.Dirty() || m.doc.Session().Revision() != rev {
		t.Fatal("retry failed to restore material and dependency", err, items, e.status)
	}
	e.shortcut(key(platform.KeyEscape))
}
