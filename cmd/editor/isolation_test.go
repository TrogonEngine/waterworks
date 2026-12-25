package main

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
)

// NumGoroutine can count a batch of dead goroutines while the runtime
// moves them between free lists. Request a nonempty profile for a consistent
// snapshot. Even if the buffer is too small, n is the required record count.
func playGoroutineCount() int {
	n, _ := runtime.GoroutineProfile(make([]runtime.StackRecord, 1))
	return n
}

func TestPlayFailureIsolation(t *testing.T) {
	e := playEditor(t)
	e.debugLevers = true
	asset := filepath.Join(e.root, "bottle.prefab")
	src, err := os.ReadFile(asset)
	if err != nil {
		t.Fatal(err)
	}
	baseline := playGoroutineCount()
	pos := e.position()
	id := e.rows[e.selected].id
	for i := range 100 {
		if err := e.startPlay(); err != nil {
			t.Fatal(i, err)
		}
		p := e.play
		if p.prefs != settings.Defaults("en") {
			t.Fatal("preferences leaked", i)
		}
		p.prefs.Master = .25
		p.prefs.Language = "pt-BR"
		e.shortcut(key(platform.KeyF1 + 7))
		if !p.ejected {
			t.Fatal("eject", i)
		}
		// One edit step must survive Stop, while a play-only transform dies.
		pos[0] += .001
		if err := e.doc.Edit("nudge", core.SetField(id, world.TransformComponentID, 1, core.Vec3Value(pos))); err != nil {
			t.Fatal(err)
		}
		view, _ := world.StoreOf(p.view)
		tr := view.Get(view.At(0), world.TransformComponentID).(*world.Transform)
		tr.Position[0] = 800
		e.shortcut(key(platform.KeyF1 + 7))
		if p.ejected {
			t.Fatal("resume", i)
		}
		if i == 49 {
			if err := p.sim.StartScript(p.levers.owner, "isolation.panic", panicLever); err != nil {
				t.Fatal(err)
			}
		}
		e.pending = append(e.pending, session.Frame{Forward: 1})
		e.drivePlay()
		if i == 49 {
			if !p.paused || p.failure == nil || !strings.Contains(p.failure.Error(), "isolation.panic") {
				t.Fatal(p.failure)
			}
		} else if p.failure != nil {
			t.Fatal(i, p.failure)
		}
		if err := e.stopPlay(); err != nil {
			t.Fatal(i, err)
		}
		if p.view.Alive() || e.position() != pos || e.doc.Revision() != uint64(i+1) {
			t.Fatal("world or history leaked", i)
		}
		if n := playGoroutineCount(); n > baseline+2 {
			stacks := make([]byte, 64<<10)
			size := runtime.Stack(stacks, true)
			t.Fatalf("cycle %d goroutines %d -> %d\n%s", i, baseline, n, stacks[:size])
		}
		b, err := os.ReadFile(asset)
		if err != nil || !bytes.Equal(src, b) {
			t.Fatal("shared prefab changed", i, err)
		}
	}
	for range 100 {
		if err := e.doc.Undo(); err != nil {
			t.Fatal(err)
		}
	}
	if e.doc.Dirty() {
		t.Fatal("extra edit steps")
	}
}

func TestPlayInspectorOverhead(t *testing.T) {
	e := playEditor(t)
	if err := e.startPlay(); err != nil {
		t.Fatal(err)
	}
	e.paintOverlay(1440, 900)
	samples := make([]time.Duration, 1000)
	for i := range samples {
		e.pending = append(e.pending, session.Frame{})
		e.drivePlay()
		start := time.Now()
		// Count the panel read model even on frames that reuse the overlay.
		packet := e.packet()
		e.paintOverlay(1440, 900)
		samples[i] = time.Since(start)
		if packet.Name == "" || e.play.failure != nil {
			t.Fatal(i, e.play.failure)
		}
	}
	slices.Sort(samples)
	t.Logf("1440x900 inspector packet + cached overlay CPU p99=%s n=%d", samples[989], len(samples))
}
