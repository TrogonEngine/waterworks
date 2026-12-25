package main

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/render"
	"github.com/trogonengine/waterworks/game/rooms"
)

// Run on an isolated display. Expose, resize and focus events legitimately
// trigger redraws, so an interactive desktop is unsuitable for this test.
func TestEditorIdleDrawsNothing(t *testing.T) {
	if os.Getenv("GOD3_TEST_IDLE") != "1" {
		t.Skip("needs an isolated window server")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	e := &editor{root: t.TempDir(), file: "waterworks.scene", distance: 13, angle: .43, mode: translate}
	if err := os.WriteFile(filepath.Join(e.root, e.file), rooms.Level(), 0600); err != nil {
		t.Fatal(err)
	}
	app, err := e.newApp(slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	// Updates can publish a complete packet long after the only draw.
	// Count geometry in the packet actually submitted for presentation.
	submitted := -1
	err = app.AddSystem(core.Render, core.System{Name: "test.visible", After: []string{render.SystemDraw}, ReadsRes: core.Types(core.T[*gfx.Packets]()), Run: func(ctx *core.SystemCtx) {
		if p, ok := ctx.MustResource[*gfx.Packets]().Front(); ok {
			submitted = len(p.Instances)
		}
	}})
	if err != nil {
		t.Fatal(err)
	}
	var settled time.Time
	var draws, images, rev uint64
	var elapsed time.Duration
	requested, checked := false, false
	err = app.AddSystem(core.Update, core.System{Name: "test.idle", After: []string{"editor.dispatch"}, Run: func(*core.SystemCtx) {
		s := e.win.Stats()
		if s.Images == 0 {
			return
		}
		if settled.IsZero() {
			draws, images = s.Draws, s.Images
			settled = time.Now().Add(time.Second)
			return
		}
		if time.Now().Before(settled) {
			draws, images = s.Draws, s.Images
			return
		}
		if s.Draws != draws && !requested {
			t.Errorf("idle draws %d", s.Draws-draws)
			app.RequestQuit()
			return
		}
		if time.Since(settled) < 5*time.Second {
			return
		}
		if !requested {
			packet, ok := app.MustResource[*gfx.Packets]().Front()
			if !ok || len(packet.Instances) == 0 || submitted != len(packet.Instances) {
				t.Errorf("editor went idle with %d submitted mesh instances", submitted)
				app.RequestQuit()
				return
			}
			t.Logf("settled with %d mesh instances in %d images", len(packet.Instances), images)
			elapsed = time.Since(settled)
			requested = true
			rev = e.doc.Revision()
			if err := app.Post(func() { e.shortcut(chord{key: platform.KeyRight}) }); err != nil {
				t.Error(err)
				app.RequestQuit()
			}
			return
		}
		if e.doc.Revision() == rev {
			return
		}
		if !checked {
			checked = true
			return
		}
		if s.Images != images+1 || e.drawnRevision != e.doc.Revision() {
			t.Errorf("first frame after edit: images %d, revision %d want %d", s.Images-images, e.drawnRevision, e.doc.Revision())
		}
		t.Logf("idle %v, zero draws, %d new image after edit", elapsed, s.Images-images)
		app.RequestQuit()
	}})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err = e.win.Drive(ctx, app); err != nil {
		t.Fatal(err)
	}
	if !checked || e.err != nil {
		t.Fatal("probe incomplete", e.err)
	}
}
