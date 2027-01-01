package main

import (
	"context"
	"log/slog"
	"os"
	"runtime"
	"testing"
	"time"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/platform"
)

// This test takes ownership of the system clipboard. Run only in an isolated
// compositor. Input is injected in the editor, without an IME or a second client.
func TestInspectorNativeClipboard(t *testing.T) {
	if os.Getenv("GOD3_TEST_NATIVE_CLIPBOARD") != "1" {
		t.Skip("isolated display only")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	e := &editor{file: "waterworks.scene", root: t.TempDir(), angle: .43, distance: 13, mode: translate}
	copyWindowProject(t, e.root)
	app, err := e.newApp(slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	stage := 0
	err = app.AddSystem(core.Update, core.System{Name: "test.clip", After: []string{"editor.dispatch"}, Run: func(*core.SystemCtx) {
		if e.win.Stats().Images == 0 || !e.win.Focused() {
			return
		}
		if err := app.Post(func() {
			switch stage {
			case 0:
				startName(t, e)
				enterText(e, "água給")
				e.shortcut(ctrl(platform.KeyA))
				e.shortcut(ctrl(platform.KeyX))
				if e.fields.message != "" || e.fields.history[e.fields.cursor].text != "" {
					t.Error("cut", e.fields.message)
					app.RequestQuit()
					return
				}
			case 1:
				enterText(e, "A")
				e.shortcut(ctrl(platform.KeyV))
				if e.fields.message != "" || e.fields.history[e.fields.cursor].text != "Aágua給" {
					t.Error("paste", e.fields.message)
					app.RequestQuit()
					return
				}
				e.shortcut(key(platform.KeyEnter))
			case 2:
				if e.rows[e.selected].name != "Aágua給" || e.doc.Revision() != 1 {
					t.Error(e.status)
				}
				app.RequestQuit()
			}
			stage++
		}); err != nil {
			t.Error(err)
			app.RequestQuit()
		}
	}})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err = e.win.Drive(ctx, app); err != nil || e.err != nil || stage < 3 {
		t.Fatal(stage, err, e.err, e.status)
	}
}
