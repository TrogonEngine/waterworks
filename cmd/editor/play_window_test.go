package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"runtime"
	"testing"
	"time"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/platform"
)

// Time the first F5 in a fresh editor, including extraction, GPU submission
// and the update following the first image with a running simulation.
func TestPlayStartWindow(t *testing.T) {
	if os.Getenv("GOD3_TEST_PLAY_WINDOW") != "1" {
		t.Skip("requires an isolated display")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	e := &editor{missionNow: os.Getenv("GOD3_TEST_PLAY_MANUAL") != "1", file: "waterworks.scene", root: t.TempDir(), angle: .43, distance: 13, mode: translate}
	copyWindowProject(t, e.root)
	app, err := e.newApp(slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	source := "F5"
	if os.Getenv("GOD3_TEST_PLAY_BUTTON") == "1" {
		source = "Play button"
	}
	var start time.Time
	var elapsed time.Duration
	var image uint64
	var failure error
	stage := 0
	err = app.AddSystem(core.Update, core.System{Name: "test.play.start", After: []string{"editor.dispatch"}, Run: func(*core.SystemCtx) {
		n := e.win.Stats().Images
		if n == 0 || failure != nil {
			return
		}
		switch stage {
		case 0:
			if e.missionNow && (e.lab == nil || !e.lab.mission || e.lab.focus) {
				failure = fmt.Errorf("expected unfocused agent workspace")
				app.RequestQuit()
				return
			}
			stage++
			image = n
			failure = app.Post(func() {
				for range 5 {
					if err := e.nextRoom(); err != nil {
						failure = err
						app.RequestQuit()
						return
					}
				}
				if len(e.opened) != 6 || e.file != "maps.scene" {
					failure = fmt.Errorf("opened %d, active %s", len(e.opened), e.file)
					app.RequestQuit()
				}
			})
		case 1:
			if n <= image {
				return
			}
			stage++
			start = time.Now()
			if source == "Play button" {
				p := e.packet()
				b := p.Controls().Play
				x, y := float32(b.Min.X+b.Max.X)/2, float32(b.Min.Y+b.Max.Y)/2
				w, h := e.win.FramebufferSize()
				x *= float32(w) / float32(p.Width)
				y *= float32(h) / float32(p.Height)
				for _, kind := range []core.InputKind{core.InputPointer, core.InputPress, core.InputRelease} {
					if b.Empty() || !app.Input().Push(core.InputEvent{Device: core.DeviceMouse, Kind: kind, X: x, Y: y}) {
						failure = fmt.Errorf("play click rejected")
						app.RequestQuit()
						return
					}
				}
				return
			}
			for _, kind := range []core.InputKind{core.InputPress, core.InputRelease} {
				if !app.Input().Push(core.InputEvent{Device: core.DeviceKeyboard, Kind: kind, Code: platform.KeyF1 + 4}) {
					failure = fmt.Errorf("F5 rejected")
					app.RequestQuit()
					return
				}
			}
		case 2:
			if e.play == nil || e.play.sim.Tick() == 0 || e.lab != nil {
				return
			}
			image = n
			stage++
		case 3:
			if n <= image {
				return
			}
			elapsed = time.Since(start)
			stage++
			app.RequestQuit()
		}
	}})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err = e.win.Drive(ctx, app); err != nil || e.err != nil || failure != nil || stage != 4 {
		t.Fatal(stage, err, e.err, failure, e.status)
	}
	t.Log(source, "through first running image, six documents", elapsed)
	if elapsed >= time.Second {
		t.Error("Play exceeded 1 s")
	}
}
