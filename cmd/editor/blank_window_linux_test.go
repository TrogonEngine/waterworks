package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/platform"
)

// Run only on an isolated Xvfb display; the capture reads the root window.
// GOD3_BLANK_CAPTURE_DIR keeps empty.png, shortcut.png and button.png.
func TestBlankSceneWindow(t *testing.T) {
	if os.Getenv("GOD3_TEST_BLANK_WINDOW") != "1" {
		t.Skip("requires an isolated Xvfb display")
	}
	out := os.Getenv("GOD3_BLANK_CAPTURE_DIR")
	if out == "" {
		out = t.TempDir()
	}
	if err := os.MkdirAll(out, 0700); err != nil {
		t.Fatal(err)
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	e := &editor{file: "blank.scene", root: t.TempDir(), angle: .43, distance: 9, mode: translate}
	copyWindowProject(t, e.root)
	if err := os.WriteFile(filepath.Join(e.root, e.file), []byte(`{"schema_version":1,"entities":[]}`), 0600); err != nil {
		t.Fatal(err)
	}
	app, err := e.newApp(slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Second)
	defer cancel()
	capture := func(name string) error {
		return exec.CommandContext(ctx, "import", "-window", "root", "-depth", "8", filepath.Join(out, name)).Run()
	}
	var failure error
	var after, wait uint64 = 0, 8
	stage := 0
	step := func() error {
		switch stage {
		case 0:
			if p := e.packet(); !p.Empty || p.Controls().AddBlock.Empty() || p.Controls().FirstBlock.Empty() {
				return fmt.Errorf("blank scene shows no add block controls")
			}
			if err := capture("empty.png"); err != nil {
				return err
			}
			e.shortcut(chord{platform.KeyN, true, true})
			if len(e.rows) != 1 {
				return fmt.Errorf("Ctrl+Shift+N added %d rows: %s", len(e.rows), e.status)
			}
		case 1:
			if err := capture("shortcut.png"); err != nil {
				return err
			}
			p := e.packet()
			b := p.Controls().AddBlock
			c := b.Min.Add(b.Max).Div(2)
			if !e.chromeClick(core.InputPress, c.X, c.Y) || len(e.rows) != 2 {
				return fmt.Errorf("button added %d rows: %s", len(e.rows), e.status)
			}
		case 2:
			if err := capture("button.png"); err != nil {
				return err
			}
			e.shortcut(ctrl(platform.KeyZ))
			e.shortcut(ctrl(platform.KeyZ))
			if len(e.rows) != 0 || e.doc.Dirty() {
				return fmt.Errorf("undo left %d rows", len(e.rows))
			}
		}
		return nil
	}
	err = app.AddSystem(core.Update, core.System{Name: "test.blank", After: []string{"editor.dispatch"}, Run: func(*core.SystemCtx) {
		images := e.win.Stats().Images
		if images <= after || e.layer == nil || failure != nil || stage >= 3 {
			return
		}
		if err := app.Post(func() {
			after = images
			// Let the block mesh upload and its pipeline settle.
			if images < wait {
				e.layer = nil
				return
			}
			failure = step()
			if failure == nil {
				t.Logf("stage %d image %d, output %s", stage, images, out)
				stage++
				wait = images + 4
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
