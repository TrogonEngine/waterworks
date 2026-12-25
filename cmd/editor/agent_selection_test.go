//go:build agentapi

package main

import (
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/trogonengine/trogon/core/contracts/agent"
	"github.com/trogonengine/trogon/core/contracts/ui"
	"github.com/trogonengine/waterworks/cmd/internal/agenthost"
)

// screen reads the display's framebuffer, which Xvfb -fbdir keeps in an
// xwd file: a big-endian header, the colour map, then the pixels.
func (h *editorHost) screen(t *testing.T) *image.RGBA {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(h.dir, "Xvfb_screen0"))
	if err != nil || len(b) < 100 {
		t.Fatal("no framebuffer: ", err)
	}
	field := func(i int) int { return int(binary.BigEndian.Uint32(b[4*i:])) }
	width, height, bits, stride := field(4), field(5), field(11), field(12)
	if bits != 32 || width != 1440 || height != 900 {
		t.Fatalf("framebuffer of %dx%d at %d bits", width, height, bits)
	}
	pixels := b[field(0)+12*field(19):]
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := range height {
		for x := range width {
			p := pixels[y*stride+4*x:]
			img.SetRGBA(x, y, color.RGBA{R: p[2], G: p[1], B: p[0], A: 255})
		}
	}
	return img
}

// haloBounds bounds the pixels of r that took the first agent's colour
// since before: the scene has orange things of its own.
func haloBounds(before, img *image.RGBA, r image.Rectangle) (b image.Rectangle) {
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if c := img.RGBAAt(x, y); c != before.RGBAAt(x, y) && c.R > 240 && c.G > 120 && c.G < 160 && c.B < 90 {
				b = b.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	return b
}

// TestEditorAgentSelection selects and enlarges the crate through the
// bridge, as an MCP client does, and reads the halo off the editor's
// window. TROGON_SHOTS names a directory to keep the pictures in.
func TestEditorAgentSelection(t *testing.T) {
	h := startEditorHost(t)
	m := agenthost.StartBridge(t, agenthost.BuildBridge(t, t.TempDir()), h.socket, "claude", h.tokens)
	const doc = "edit:waterworks.scene"
	var crate uuid.UUID
	var tree agent.TreeResult
	m.Call("world", "tree", map[string]any{"world": doc}, &tree)
	for _, row := range tree.Entities {
		if row.Name.Text == "crate" {
			crate = row.ID
		}
	}
	if crate == (uuid.UUID{}) {
		t.Fatalf("no crate among %d entities", len(tree.Entities))
	}
	view := ui.Dock{Bottom: 2150}.Viewport(1440, 900).Inset(60) // without the border's glow and the bar
	var before *image.RGBA
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(100 * time.Millisecond) {
		// The first call already put up the bar: wait for the window, and
		// for two pictures alike.
		img := h.screen(t)
		if before != nil && img.RGBAAt(700, 20) != (color.RGBA{A: 255}) && slices.Equal(img.Pix, before.Pix) {
			break
		}
		if before = img; time.Now().After(deadline) {
			t.Fatalf("the window never settled\n%s", h.out.String())
		}
	}
	shot := func(name string, ok func(image.Rectangle) bool) (n image.Rectangle) {
		t.Helper()
		var img *image.RGBA
		for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(100 * time.Millisecond) {
			img = h.screen(t)
			if n = haloBounds(before, img, view); ok(n) || time.Now().After(deadline) {
				break
			}
		}
		if dir := os.Getenv("TROGON_SHOTS"); dir != "" {
			f, err := os.Create(filepath.Join(dir, name+".png"))
			if err != nil {
				t.Fatal(err)
			}
			if err := png.Encode(f, img); err != nil {
				t.Fatal(err)
			}
			if err := f.Close(); err != nil {
				t.Fatal(err)
			}
		}
		if !ok(n) {
			t.Errorf("%s: halo in %v\n%s", name, n, h.out.String())
		}
		return n
	}

	var sel agent.SelectionResult
	m.Call("selection", "get", map[string]any{"world": doc}, &sel)
	if len(sel.Human) == 0 || len(sel.Selection) != 0 {
		t.Errorf("selection.get before selecting: %+v", sel)
	}
	m.Call("selection", "set", map[string]any{"world": doc, "entities": []uuid.UUID{crate}}, &sel)
	if len(sel.Selection) != 1 || sel.Selection[0].Entity != crate || sel.Selection[0].Min == nil {
		t.Fatalf("selection.set: %+v", sel)
	}
	lo, hi := *sel.Selection[0].Min, *sel.Selection[0].Max
	small := shot("selected", func(b image.Rectangle) bool { return b.Dx() > 40 && b.Dy() > 40 })

	// The pixel the renderer draws the crate at names it, too.
	mid := [3]float32{(lo[0] + hi[0]) / 2, (lo[1] + hi[1]) / 2, (lo[2] + hi[2]) / 2}
	cam := map[string]any{"eye": [3]float32{mid[0] + .5, mid[1] + 2.5, mid[2] + .5}, "target": mid}
	m.CaptureFrom(doc, cam["eye"].([3]float32), mid, 320, 200)
	m.Call("selection", "set", map[string]any{"world": doc, "at": [2]int{160, 100}, "camera": cam, "width": 320, "height": 200}, &sel)
	if sel.Method != "ids" || len(sel.Selection) != 1 || sel.Selection[0].Entity != crate {
		t.Errorf("selection.set at a pixel: %+v", sel)
	}

	var moved agent.SelectionTransformResult
	m.Call("selection", "transform", map[string]any{"world": doc, "scale": [3]float32{2, 2, 2}, "translate": [3]float32{0, .5, 0}, "idempotency_key": "grow"}, &moved)
	if len(moved.Selection) != 1 || moved.Selection[0].Min == nil || moved.Undo == 0 {
		t.Fatalf("selection.transform: %+v", moved)
	}
	for k := range 3 {
		was, is := hi[k]-lo[k], moved.Selection[0].Max[k]-moved.Selection[0].Min[k]
		if d := is - 2*was; d > .01 || d < -.01 {
			t.Errorf("axis %d is %v wide, was %v", k, is, was)
		}
	}
	// The halo follows the crate the 3D view now shows twice as large. The
	// agent's name is above it, so measure on the other sides.
	shot("edited", func(b image.Rectangle) bool { return b.Max.X > small.Max.X+15 && b.Max.Y > small.Max.Y+8 })
	m.Call("selection", "set", map[string]any{"world": doc}, &sel)
	shot("cleared", image.Rectangle.Empty)
	if len(sel.Selection) != 0 {
		t.Errorf("still selected: %+v", sel.Selection)
	}
}
