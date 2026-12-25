package main

import (
	"context"
	"image"
	"log/slog"
	"os"
	"runtime"
	"testing"
	"time"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/core/contracts/ui"
	"github.com/trogonengine/trogon/render"
)

// Observe packets and actual GPU output across a splitter drag, including
// a move that changes both edges without changing the panel size.
func TestViewportWindow(t *testing.T) {
	if os.Getenv("GOD3_TEST_VIEWPORT") != "1" {
		t.Skip("requires an isolated display")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	e := &editor{file: "waterworks.scene", root: t.TempDir(), angle: .43, distance: 13, mode: translate}
	copyWindowProject(t, e.root)
	app, err := e.newApp(slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	var frames []image.Rectangle
	err = app.AddSystem(core.Render, core.System{Name: "test.panel", After: []string{"editor.overlay"},
		ReadsRes: core.Types(core.T[*gfx.Packets](), core.T[gfx.Renderer]()), Run: func(ctx *core.SystemCtx) {
			p, ok := ctx.MustResource[*gfx.Packets]().Front()
			if !ok || len(p.Views) != 1 || len(p.Instances) == 0 || len(frames) >= 4 {
				return
			}
			w, h := e.win.FramebufferSize()
			want := e.surfacePanel(w, h)
			v := p.Views[0]
			got := image.Rect(int(v.X), int(v.Y), int(v.X+v.Width), int(v.Y+v.Height))
			s := ctx.MustResource[gfx.Renderer]().(*render.Renderer).Stats()
			if v.Target != gfx.TargetPanel || got != want || int(s.OutputWidth) != want.Dx() || int(s.OutputHeight) != want.Dy() {
				t.Errorf("panel %v want %v target %v, GPU %dx%d", got, want, v.Target, s.OutputWidth, s.OutputHeight)
				app.RequestQuit()
				return
			}
			if len(frames) > 0 && got == frames[len(frames)-1] {
				return
			}
			frames = append(frames, got)
			t.Logf("surface %dx%d scale %.2f, panel %v GPU %dx%d", w, h, e.win.ScaleFactor(), got, s.OutputWidth, s.OutputHeight)
			if len(frames) == 4 {
				app.RequestQuit()
				return
			}
			stage := len(frames)
			if err := app.Post(func() {
				if stage == 1 {
					e.dockInput(core.InputPress, ui.EditorLeft, 200)
					e.dockInput(core.InputRelease, e.width/4, 200)
					e.dock.Right = 2500
				} else if stage == 2 {
					// Translate without hitting the inspector minimum,
					// even on a 960-pixel logical layer.
					e.dock.Left = 2750
					e.dock.Right = 2250
					e.layer = nil
				} else {
					// Request another translation. At 144 DPI without
					// Xft.dpi the inspector can hit its minimum here.
					e.dock.Left = 3000
					e.dock.Right = 2000
					e.layer = nil
				}
			}); err != nil {
				t.Error(err)
				app.RequestQuit()
			}
		}})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err = e.win.Drive(ctx, app); err != nil {
		t.Fatal(err)
	}
	if len(frames) != 4 || frames[1].Dx() >= frames[0].Dx() || frames[2].Min.X <= frames[1].Min.X || frames[2].Size() != frames[1].Size() || frames[3].Min.X <= frames[2].Min.X || e.err != nil {
		t.Fatal(frames, e.err)
	}
}
