package main

import (
	"bytes"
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
	"github.com/trogonengine/trogon/editor/document"
	"github.com/trogonengine/waterworks/game/rooms"
)

// Both launches use the editor plugin, a real surface and a temporary
// project. Kill only the first child, after its writer reports durability.
func TestEditorWindowExternalRecovery(t *testing.T) {
	t.Setenv("GOD3_TEST_SAVE_BETWEEN", "1")
	t.Setenv("GOD3_TEST_EDIT_DISK", "1")
	testEditorWindowRecovery(t)
}

func TestEditorWindowSegmentRecovery(t *testing.T) {
	t.Setenv("GOD3_TEST_SAVE_BETWEEN", "1")
	testEditorWindowRecovery(t)
}

func TestEditorWindowCrashRecovery(t *testing.T) { testEditorWindowRecovery(t) }

func testEditorWindowRecovery(t *testing.T) {
	if os.Getenv("GOD3_TEST_CRASH_WINDOW") != "1" {
		t.Skip("requires an isolated display")
	}
	if root := os.Getenv("GOD3_CRASH_WINDOW_ROOT"); root != "" {
		runRecoveryWindow(t, root, os.Getenv("GOD3_CRASH_WINDOW_REOPEN") == "yes")
		return
	}
	root := t.TempDir()
	scene := filepath.Join(root, "waterworks.scene")
	if err := os.WriteFile(scene, rooms.Level(), 0600); err != nil {
		t.Fatal(err)
	}
	rename := func(data []byte) []byte {
		return bytes.Replace(data, []byte(`"wall east"`), []byte(`"wall east external"`), 1)
	}
	external := os.Getenv("GOD3_TEST_EDIT_DISK") == "1"
	for _, mode := range []string{"no", "yes"} {
		if mode == "yes" && external {
			data, err := os.ReadFile(scene)
			if err != nil {
				t.Fatal(err)
			}
			edited := rename(data)
			if bytes.Equal(edited, data) {
				t.Fatal("missing external edit target")
			}
			if err := core.WriteFileAtomic(scene, edited); err != nil {
				t.Fatal(err)
			}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		child := exec.CommandContext(ctx, os.Args[0], "-test.v", "-test.run=^TestEditorWindowCrashRecovery$")
		child.Env = append(os.Environ(), "GOD3_CRASH_WINDOW_ROOT="+root, "GOD3_CRASH_WINDOW_REOPEN="+mode)
		child.Stdout, child.Stderr = os.Stdout, os.Stderr
		if err := child.Start(); err != nil {
			t.Fatal(err)
		}
		if mode == "no" {
			for ctx.Err() == nil {
				if _, err := os.Stat(filepath.Join(root, "before")); err == nil {
					break
				}
				time.Sleep(20 * time.Millisecond)
			}
			if err := child.Process.Kill(); err != nil {
				t.Error(err)
			}
		}
		err := child.Wait()
		if ctx.Err() != nil || (err == nil) != (mode == "yes") {
			t.Fatalf("reopen=%s %v %v", mode, err, ctx.Err())
		}
	}
	read := func(name string) []byte {
		b, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	before, after := read("before"), read("after")
	saved := rooms.Level()
	if os.Getenv("GOD3_TEST_SAVE_BETWEEN") == "1" {
		saved = read("saved")
		if bytes.Equal(saved, rooms.Level()) || bytes.Equal(saved, before[16:]) {
			t.Fatal("expected both saved and unsaved edits")
		}
	}
	if external {
		saved = rename(before[16:])
	}
	if !bytes.Equal(before, after) || !bytes.Equal(read("waterworks.scene"), saved) {
		t.Fatalf("hashes %.16s and %.16s, canonical bytes equal %t, save unchanged %t", before, after, bytes.Equal(before[16:], after[16:]), bytes.Equal(read("waterworks.scene"), saved))
	}
	t.Logf("world %s, canonical bytes %d", before[:16], len(before)-16)
}

func runRecoveryWindow(t *testing.T, root string, reopen bool) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	e := &editor{file: "waterworks.scene", root: root, angle: .43, distance: 13, mode: translate, recovery: document.Recovery{Replay: reopen}}
	app, err := e.newApp(slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	// World.StateHash includes the application tick. Compare the two
	// launches at the same simulation tick, independently of disk speed.
	var hash uint64
	sampled := false
	err = app.AddSystem(core.FixedUpdate, core.System{Name: "test.sample", Run: func(ctx *core.SystemCtx) {
		if ctx.Time().Tick == 120 {
			hash = e.doc.World().StateHash()
			sampled = true
		}
	}})
	if err != nil {
		t.Fatal(err)
	}
	edited, written := false, false
	err = app.AddSystem(core.Update, core.System{Name: "test.journal", After: []string{"editor.dispatch"}, Run: func(*core.SystemCtx) {
		if written || e.win.Stats().Images == 0 {
			return
		}
		if !edited && !reopen {
			edited = true
			e.err = app.Post(func() {
				for i := range 5 {
					e.shortcut(key(platform.KeyRight))
					if i == 1 && os.Getenv("GOD3_TEST_SAVE_BETWEEN") == "1" {
						if err := e.doc.Save(); err != nil {
							e.err = err
							app.RequestQuit()
							return
						}
						b, err := os.ReadFile(filepath.Join(root, "waterworks.scene"))
						if err == nil {
							err = core.WriteFileAtomic(filepath.Join(root, "saved"), b)
						}
						if err != nil {
							e.err = err
							app.RequestQuit()
							return
						}
					}
				}
			})
			return
		}
		n, _, failure := e.doc.JournalStatus()
		if failure != nil {
			e.err = failure
			app.RequestQuit()
			return
		}
		if !sampled || n != 5 || e.doc.PendingJournal() != 0 {
			return
		}
		written = true
		name := "before"
		if reopen {
			name = "after"
		}
		b, err := e.doc.Snapshot()
		if err == nil {
			err = core.WriteFileAtomic(filepath.Join(root, name), append(fmt.Appendf(nil, "%016x", hash), b...))
		}
		if err == nil && reopen && os.Getenv("GOD3_TEST_EDIT_DISK") == "1" {
			if !e.doc.PendingMerge() {
				err = fmt.Errorf("expected pending merge")
			} else {
				// Match editor.dispatch. A replacement is an external batch
				// and may only run at the application safe point.
				err = app.Post(func() {
					e.shortcut(ctrl(platform.KeyS))
					if e.doc.Dirty() || e.conflict != nil {
						e.err = fmt.Errorf("save failed: %s", e.status)
					}
					app.RequestQuit()
				})
				if err == nil {
					return
				}
			}
		}
		e.err = err
		if reopen || err != nil {
			app.RequestQuit()
		}
	}})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err = e.win.Drive(ctx, app); err != nil || !written || e.err != nil {
		t.Fatal(err, written, e.err)
	}
}
