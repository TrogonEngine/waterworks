package main

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/waterworks/game/rooms"
)

// TestIMEWindow composes, cancels and commits 給水ポンプ in the name field
// of a real editor window through Wayland text-input-v3 (M4a.16), undoes it
// in one step, then commits é and @ and saves. It needs
// a nested compositor whose input method is trogon/tools/fakeim, with
// FAKEIM_CONTROL and FAKEIM_LOG naming its command FIFO and log.
func TestIMEWindow(t *testing.T) {
	ctl, imLog := os.Getenv("FAKEIM_CONTROL"), os.Getenv("FAKEIM_LOG")
	if os.Getenv("GOD3_TEST_IDLE") != "1" || ctl == "" || imLog == "" {
		t.Skip("needs an isolated Wayland compositor with fakeim")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	e := &editor{root: t.TempDir(), file: "waterworks.scene", distance: 13, angle: .43}
	if err := os.WriteFile(filepath.Join(e.root, e.file), rooms.Level(), 0600); err != nil {
		t.Fatal(err)
	}
	app, err := e.newApp(slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	command := func(s string) {
		go func() {
			if err := os.WriteFile(ctl, []byte(s+"\n"), 0); err != nil {
				t.Error(err)
			}
		}()
	}
	activations := func() int {
		b, _ := os.ReadFile(imLog)
		return strings.Count(string(b), "\nactivate")
	}
	pushKey := func(code uint16, ctrl bool) {
		in := app.Input()
		if ctrl {
			in.Push(core.InputEvent{Kind: core.InputPress, Device: core.DeviceKeyboard, Code: platform.KeyLeftControl})
		}
		in.Push(core.InputEvent{Kind: core.InputPress, Device: core.DeviceKeyboard, Code: code})
		in.Push(core.InputEvent{Kind: core.InputRelease, Device: core.DeviceKeyboard, Code: code})
		if ctrl {
			in.Push(core.InputEvent{Kind: core.InputRelease, Device: core.DeviceKeyboard, Code: platform.KeyLeftControl})
		}
	}
	text := func() string {
		if e.fields == nil || e.fields.history == nil {
			return ""
		}
		return e.fields.history[e.fields.cursor].text
	}
	var name string
	var steps, active int
	stage := 0
	err = app.AddSystem(core.Update, core.System{Name: "test.ime", After: []string{"editor.dispatch"}, Run: func(*core.SystemCtx) {
		if e.win.Stats().Images < 1 || !e.win.Focused() {
			return
		}
		switch stage {
		case 0: // open the name field of the selected entity, caret at the end
			e.shortcut(ctrl(platform.KeyI))
			if e.fields == nil {
				t.Error("no field panel", e.status)
				app.RequestQuit()
				return
			}
			for i, f := range e.fields.rows {
				if f.Component == world.NameComponentID {
					for range i {
						e.shortcut(key(platform.KeyDown))
					}
					break
				}
			}
			e.shortcut(key(platform.KeyEnter))
			e.shortcut(key(platform.KeyEnd))
			name, steps, active = text(), e.fields.cursor, activations()
			e.syncTextInput()
		case 1:
			if activations() == active {
				return
			}
			command("preedit 15 きゅうすい")
		case 2:
			if e.ime.comp.Text != "きゅうすい" {
				return
			}
			if text() != name {
				t.Errorf("preedit changed the field to %q", text())
			}
			command("cancel")
		case 3:
			if e.ime.comp.Active {
				return
			}
			command("commit 給水ポンプ")
		case 4:
			if text() != name+"給水ポンプ" {
				return
			}
			if e.fields.cursor != steps+1 {
				t.Errorf("commit took %d undo steps", e.fields.cursor-steps)
			}
			pushKey(platform.KeyZ, true)
		case 5: // undone; commit é and @ separately
			if text() != name {
				return
			}
			command("commit é")
		case 6:
			if text() != name+"é" {
				return
			}
			command("commit @")
		case 7:
			if text() != name+"é@" {
				return
			}
			pushKey(platform.KeyEnter, false)
		case 8:
			if e.fields != nil && e.fields.history != nil {
				return
			}
			app.RequestQuit()
		default:
			return
		}
		stage++
	}})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err = e.win.Drive(ctx, app); err != nil || stage != 9 || e.err != nil {
		t.Fatal(stage, err, e.err)
	}
	if got := e.rows[e.selected].name; got != name+"é@" {
		t.Fatalf("saved name %q, want %q", got, name+"é@")
	}
}
