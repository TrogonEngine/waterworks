package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/trogonengine/trogon/contracts/platform"
	"github.com/trogonengine/trogon/contracts/ui"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/editor/browser"
	widgets "github.com/trogonengine/trogon/plugins/ui"
)

func TestMaterialInspectorSphere(t *testing.T) {
	e, project := newTestEditor(t)
	e.root = project
	defer e.browser.close()
	if err := os.Mkdir(filepath.Join(project, "assets"), 0755); err != nil {
		t.Fatal(err)
	}
	root, err := assetRoot(project)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	source := func(c color.RGBA) []byte {
		img := image.NewRGBA(image.Rect(0, 0, 1, 1))
		img.SetRGBA(0, 0, c)
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}
	tex, err := browser.Import(t.Context(), root, "tile.png", source(color.RGBA{G: 255, A: 255}))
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
	settle := func() {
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
	preview := func() *image.RGBA {
		t.Helper()
		settle()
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
	if err := root.WriteFile(tex.Path, source(color.RGBA{B: 255, A: 255}), 0600); err != nil {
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
	settle()
	if p := e.packet().Material; p.Preview != nil || !p.PreviewFailed {
		t.Fatal("missing texture not reported")
	}
	e.shortcut(ctrl(platform.KeyBackspace))
	if err := e.editMaterial(item.ID); err != nil {
		t.Fatal(err)
	}
	e.pollAssets()
	e.shortcut(key(platform.KeyEscape))
	e.layer = layer
	settle()
	if e.mat != nil || e.layer != layer {
		t.Fatal("published result after close")
	}
}
