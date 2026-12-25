package main

import (
	"bytes"
	"context"
	"fmt"
	"image"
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
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/core/contracts/ui"
	"github.com/trogonengine/trogon/core/contracts/world"
)

// TestInspectorBidiWindow edits a name in the ui#286 string "12 كتب 34" in
// the real editor window and captures the inspector twice: with "12"
// selected, which sits at the right edge of the right-to-left field, and
// with the caret at the logical end, after "34" at the left. Each capture
// must match the overlay the editor composed. Run only on an isolated
// 1440x900 Xvfb display; GOD3_BIDI_CAPTURE_DIR keeps the PNGs.
//
//	GOD3_TEST_BIDI_WINDOW=1 GOGPU_GRAPHICS_API=vulkan WAYLAND_DISPLAY= \
//	  xvfb-run -a -s '-screen 0 1440x900x24 -nolisten tcp' \
//	  go test -tags dev -count=1 -run '^TestInspectorBidiWindow$' ./cmd/editor
func TestInspectorBidiWindow(t *testing.T) {
	if os.Getenv("GOD3_TEST_BIDI_WINDOW") != "1" {
		t.Skip("requires an isolated Xvfb display")
	}
	out := os.Getenv("GOD3_BIDI_CAPTURE_DIR")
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
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Second)
	defer cancel()
	const name = "12 كتب 34"
	var failure error
	var after uint64
	var before []byte
	var selection int // left edge of the "12" selection
	stage := -1
	step := func() error {
		switch stage {
		case -1:
			e.layer = nil
		case 0:
			c := app.MustResource[gfx.Device]().Caps()
			t.Logf("%s adapter %s, driver %s", c.Backend, c.Adapter, c.Driver)
			if c.Backend != gfx.BackendVulkan || e.win.FellBack() != nil {
				return fmt.Errorf("expected Vulkan")
			}
			snapshot, err := e.doc.Snapshot()
			if err != nil {
				return err
			}
			before = snapshot
			e.shortcut(ctrl(platform.KeyI))
			if e.fields == nil {
				return fmt.Errorf("no inspector: %s", e.status)
			}
			found := false
			for i, f := range e.fields.rows {
				if f.Component == world.NameComponentID {
					for range i {
						e.shortcut(key(platform.KeyDown))
					}
					e.shortcut(key(platform.KeyEnter))
					found = true
					break
				}
			}
			if !found {
				return fmt.Errorf("no name field")
			}
			enterText(e, name)
			e.shortcut(key(platform.KeyHome))
			// Left reads forward in a right-to-left field: select "12".
			e.shortcut(chord{key: platform.KeyLeft, shift: true})
			e.shortcut(chord{key: platform.KeyLeft, shift: true})
		case 1:
			row, err := captureFieldRow(ctx, e, filepath.Join(out, "bidi-selection.png"))
			if err != nil {
				return err
			}
			// The selection block holds "12", right-aligned in the field.
			lo, hi := accentSpan(row)
			t.Logf("selection spans x %d..%d of %d", lo, hi, row.Bounds().Dx())
			if hi < row.Bounds().Dx()-40 || hi-lo < 8 || hi-lo > 40 {
				return fmt.Errorf("selection of 12 at %d..%d", lo, hi)
			}
			selection = lo
			e.shortcut(key(platform.KeyEnd))
		case 2:
			row, err := captureFieldRow(ctx, e, filepath.Join(out, "bidi-caret.png"))
			if err != nil {
				return err
			}
			// After "34", left of the Arabic word, which lies between it and
			// "12": no selection, one 2 px caret.
			lo, hi := accentSpan(row)
			t.Logf("caret at x %d..%d of %d", lo, hi, row.Bounds().Dx())
			if lo < 0 || hi-lo > 2 || lo > selection-20 {
				return fmt.Errorf("caret at %d..%d", lo, hi)
			}
			e.shortcut(key(platform.KeyEnter))
			if got := e.rows[e.selected].name; got != name || !e.doc.Dirty() {
				return fmt.Errorf("saved name %q", got)
			}
			e.shortcut(ctrl(platform.KeyZ))
			got, err := e.doc.Snapshot()
			if err != nil || e.doc.Dirty() || !bytes.Equal(before, got) {
				return fmt.Errorf("undo did not restore the scene: %v", err)
			}
			t.Log("bidi-selection.png and bidi-caret.png matched the overlay; name applied and undone")
		}
		return nil
	}
	err = app.AddSystem(core.Update, core.System{Name: "test.bidi", After: []string{"editor.dispatch"}, Run: func(*core.SystemCtx) {
		images := e.win.Stats().Images
		if images <= after || e.layer == nil || failure != nil || stage >= 3 {
			return
		}
		if err := app.Post(func() {
			after = images
			if stage < 0 && images < 8 {
				e.layer = nil
				return
			}
			failure = step()
			if failure == nil {
				stage++
			}
			if failure != nil || stage == 3 {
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
	if err != nil || failure != nil || e.err != nil || stage != 3 {
		t.Errorf("stage %d: drive=%v editor=%v check=%v status=%s", stage, err, e.err, failure, e.status)
	}
}

// captureFieldRow saves the display, checks the inspector panel against
// the overlay and returns the value column of the selected row.
func captureFieldRow(ctx context.Context, e *editor, path string) (*image.RGBA, error) {
	if e.fields == nil || e.layer == nil {
		return nil, fmt.Errorf("no focused field")
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	data, err := exec.CommandContext(ctx, "import", "-window", "root", "-depth", "8", "png:-").Output()
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		return nil, err
	}
	screen, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if screen.Bounds() != e.layer.Bounds() {
		return nil, fmt.Errorf("X11 %v overlay %v", screen.Bounds(), e.layer.Bounds())
	}
	panel := e.fields.packet(e.width, e.height)
	rect := panel.Bounds(e.width, e.height)
	for y := rect.Min.Y; y < rect.Max.Y; y++ {
		for x := rect.Min.X; x < rect.Max.X; x++ {
			r, g, b, _ := screen.At(x, y).RGBA()
			if w := e.layer.RGBAAt(x, y); uint8(r>>8) != w.R || uint8(g>>8) != w.G || uint8(b>>8) != w.B {
				return nil, fmt.Errorf("%s pixel %d,%d differs from the overlay", path, x, y)
			}
		}
	}
	w := rect.Dx()
	y := rect.Min.Y + ui.FieldTop + panel.Selected*ui.EditorRow
	value := image.Rect(rect.Min.X+w/2+20, y, rect.Min.X+w-20, y+ui.EditorRow)
	row := image.NewRGBA(image.Rect(0, 0, value.Dx(), value.Dy()))
	draw.Draw(row, row.Bounds(), screen, value.Min, draw.Src)
	return row, nil
}

// accentSpan returns the columns mostly filled with the exact field accent
// colour: the selection block or the caret. Unselected glyphs use the same
// colour but cover far less of a column. lo is -1 when there is none.
func accentSpan(row *image.RGBA) (lo, hi int) {
	const jade = 0x45d6b5 // Studio selection and focus in the rendered sRGB image
	lo, hi = -1, -1
	h := row.Bounds().Dy()
	for x := 0; x < row.Bounds().Dx(); x++ {
		n := 0
		for y := range h {
			if c := row.RGBAAt(x, y); uint32(c.R)<<16|uint32(c.G)<<8|uint32(c.B) == jade {
				n++
			}
		}
		if n >= h/2 {
			if lo < 0 {
				lo = x
			}
			hi = x
		}
	}
	return lo, hi
}
