package main

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/trogonengine/trogon/contracts/platform"
	"github.com/trogonengine/trogon/core"
)

// An isolated window measures image-to-image intervals, including the
// compositor. Set GOD3_TEST_SCROLL=1 and run from cmd/editor.
func TestEditorScrollWindow(t *testing.T) {
	if os.Getenv("GOD3_TEST_SCROLL") != "1" {
		t.Skip("requires an isolated display")
	}
	measureEditorWindow(t, false)
}

func TestEditorDragWindow(t *testing.T) {
	if os.Getenv("GOD3_TEST_DRAG") != "1" {
		t.Skip("requires an isolated display")
	}
	measureEditorWindow(t, true)
}

func measureEditorWindow(t *testing.T, drag bool) {
	t.Helper()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	e := &editor{noVSync: os.Getenv("GOD3_TEST_UNCAPPED") == "1", file: "waterworks.scene", root: t.TempDir(), angle: .43, distance: 13, mode: translate}
	copyWindowProject(t, e.root)
	app, err := e.newApp(slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	var last time.Time
	var prev uint64
	var raw, frames int
	const warmup = 60
	samples := make([]time.Duration, 0, 600)
	var begin, end runtime.MemStats
	var failure error
	var original []byte
	err = app.AddSystem(core.Update, core.System{Name: "test.scroll", After: []string{"editor.dispatch"}, Run: func(*core.SystemCtx) {
		n := e.win.Stats().Images
		if n == prev || len(samples) == cap(samples) {
			return
		}
		prev = n
		if drag && raw == 0 {
			failure = app.Post(func() {
				original, failure = e.startMeasuredDrag()
				if failure != nil {
					app.RequestQuit()
					return
				}
				raw = len(e.rows)
			})
			return
		}
		if !drag && len(e.hierarchy) == 0 {
			failure = app.Post(func() {
				failure = e.toggleHierarchy()
				if failure == nil && len(e.hierarchy) == 6 {
					e.hierarchy = e.hierarchy[:5]
				}
				e.layer = nil
				if failure != nil {
					app.RequestQuit()
				}
			})
			return
		}
		if e.buildingHierarchy() {
			return
		}
		if raw == 0 {
			raw = e.rowCount()
			failure = app.Post(func() {
				if failure = e.fillHierarchyFixture(); failure != nil {
					app.RequestQuit()
					return
				}
				e.scroll = 900
			})
			return
		}
		now := time.Now()
		if frames == warmup {
			runtime.ReadMemStats(&begin)
		}
		if frames > warmup {
			samples = append(samples, now.Sub(last))
		}
		if len(samples) == cap(samples) {
			runtime.ReadMemStats(&end)
			if drag {
				failure = app.Post(func() {
					failure = e.finishMeasuredDrag(original)
					app.RequestQuit()
				})
				return
			}
			app.RequestQuit()
			return
		}
		frames++
		last = now
		if drag {
			failure = app.Post(func() {
				d := e.drag
				at := d.origin.Add(d.unit.Mul(float32(frames % 76)))
				if _, failure = e.previewDrag(at[0], at[1], false); failure != nil {
					app.RequestQuit()
				}
			})
			return
		}
		e.handle(core.InputEvent{Kind: core.InputScroll, Device: core.DeviceMouse, Y: 1}, false, 50, 150)
	}})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	defer cancel()
	if err = e.win.Drive(ctx, app); err != nil {
		t.Fatal(err)
	}
	if failure != nil || e.err != nil || len(samples) != cap(samples) || !drag && e.drawnFirst != 900+3*frames {
		t.Fatal(failure, e.err, len(samples), e.drawnFirst, frames)
	}
	slices.Sort(samples)
	if drag {
		t.Logf("vsync=%t %dx%d %d rows, 1000 selected, %d images p50 %v p99 %v, whole process %d bytes/frame", !e.noVSync, e.width, e.height, raw, len(samples), samples[len(samples)/2], samples[len(samples)*99/100], (end.TotalAlloc-begin.TotalAlloc)/uint64(len(samples)))
		return
	}
	t.Logf("vsync=%t %dx%d %d original rows expanded to %d, %d images p50 %v p99 %v, whole process %d bytes/frame", !e.noVSync, e.width, e.height, raw, e.rowCount(), len(samples), samples[len(samples)/2], samples[len(samples)*99/100], (end.TotalAlloc-begin.TotalAlloc)/uint64(len(samples)))
}

func (e *editor) startMeasuredDrag() ([]byte, error) {
	for range 4 {
		if err := e.nextRoom(); err != nil {
			return nil, err
		}
	}
	first := slices.IndexFunc(e.rows, func(r entry) bool { return r.bottle })
	if first < 0 || first+999 >= len(e.rows) {
		return nil, fmt.Errorf("missing bottle fixture")
	}
	e.selectRow(first, false, false)
	e.selectRow(first+999, false, true)
	e.shortcut(key(platform.KeyF))
	e.shortcut(key(platform.KeyW))
	h := e.axes()[0]
	if !h.Visible || !e.beginDrag(h.To[0], h.To[1]) || len(e.drag.others) != 999 {
		return nil, fmt.Errorf("missing group handle")
	}
	return e.doc.Snapshot()
}

func (e *editor) finishMeasuredDrag(before []byte) error {
	d := e.drag
	at := d.origin.Add(d.unit.Mul(76))
	e.endDrag(at[0], at[1], true, false)
	if e.doc.Revision() != 1 || len(d.commands) != 1000 {
		return fmt.Errorf("drag batch failed: %s", e.status)
	}
	if err := e.doc.Undo(); err != nil {
		return err
	}
	after, err := e.doc.Snapshot()
	if err != nil {
		return err
	}
	if !bytes.Equal(before, after) {
		return fmt.Errorf("drag changed scene after undo")
	}
	return nil
}

func copyWindowProject(t *testing.T, root string) {
	t.Helper()
	paths, err := filepath.Glob("../../game/rooms/*")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range paths {
		info, err := os.Stat(name)
		if err != nil {
			t.Fatal(err)
		}
		if info.IsDir() {
			continue
		}
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(root, filepath.Base(name)), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
}
