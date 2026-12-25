package main

import (
	"math"
	"sync"
	"testing"

	"github.com/trogonengine/trogon/core"
	a "github.com/trogonengine/trogon/core/contracts/audio"
	"github.com/trogonengine/trogon/core/contracts/platform"
	audio "github.com/trogonengine/trogon/mixer"
	"github.com/trogonengine/waterworks/game/sound"
	menu "github.com/trogonengine/waterworks/game/ui"
)

func monitorGame(t *testing.T) (*nullGame, *suspendDevice) {
	t.Helper()
	g := newNullGame(t, "en")
	d := new(suspendDevice)
	f := a.Format{Channels: 6, Rate: 48000}
	m := audio.New(f, 8)
	g.output = &audio.Output{Mixer: m, Device: withMenuAudio(d)}
	g.sound = sound.New(m)
	if err := g.output.Device.Start(f, m.Render); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := g.output.Device.Close(); err != nil {
			t.Error(err)
		}
	})
	return g, d
}

// Measure the same callback that the driver calls in the game, including
// the pause command from the scene. The first two channels are front L/R.
func referencePeak(t *testing.T, d *suspendDevice) float32 {
	t.Helper()
	var buf [6 * 480]float32
	var peak float32
	for range 8 {
		d.render(buf[:])
		for i := 0; i < len(buf); i += 6 {
			if buf[i] != buf[i+1] || [4]float32(buf[i+2:i+6]) != [4]float32{} {
				t.Fatal("preview was not front stereo")
			}
			peak = max(peak, buf[i])
		}
	}
	d.render(buf[:])
	if buf != [6 * 480]float32{} {
		t.Fatal("tone exceeded 80 ms")
	}
	return peak
}

func TestAudioSliderPreview(t *testing.T) {
	for _, path := range []string{"main", "pause"} {
		t.Run(path, func(t *testing.T) {
			g, d := monitorGame(t)
			if path == "pause" {
				g.key(platform.KeyEnter)
				g.step()
				g.key(platform.KeyEscape)
				g.expect(menu.Paused, "pause.resume", 5)
			}
			frozen := g.sim.SimulationTick()
			g.clickRow(2)
			g.clickRow(0)
			g.expect(menu.Audio, "audio.master", 7)
			g.clickRow(0)
			full := referencePeak(t, d)
			if full < .149 || full > .15 || g.changed {
				t.Fatal("listening should leave settings untouched", full, g.changed)
			}
			for i := range 5 {
				g.pad(14) // decrease the selected gain by 5%
				gain := float32(.95)
				if i != 0 {
					gain *= .95
				}
				if got := referencePeak(t, d); math.Abs(float64(got-full*gain)) > 1e-6 {
					t.Fatalf("row %d peak %v, want %v", i, got, full*gain)
				}
				g.key(platform.KeyDown)
			}
			g.clickRow(4)
			g.key(platform.KeyEscape)
			if got := referencePeak(t, d); got != 0 {
				t.Fatal("preview leaked out of Audio", got)
			}
			if g.sim.SimulationTick() != frozen || g.sim.Paused() != (path == "pause") || path == "main" && g.sim.Tick() != 0 {
				t.Fatal("preview advanced or resumed the game")
			}
		})
	}
}

func TestMuteUnfocusedWithoutPause(t *testing.T) {
	g, d := monitorGame(t)
	g.prefs.PauseUnfocused = false
	clip := &a.Clip{Format: a.Format{Rate: 48000, Channels: 1}, PCM: []float32{.25, .25}, LoopEnd: 2}
	m := g.output.Mixer
	if !m.Submit(a.Command{Kind: a.Play, ID: 99, Sound: a.Sound{Clip: clip, Gain: 1, Bus: a.Music}}) {
		t.Fatal("play")
	}
	g.key(platform.KeyEnter)
	var buf [6 * 480]float32
	focus := func(x float32, silent bool) {
		t.Helper()
		before := g.sim.SimulationTick()
		g.step(core.InputEvent{Kind: core.InputFocus, X: x})
		d.render(buf[:])
		if (buf == [6 * 480]float32{}) != silent || g.sim.Paused() || g.sim.SimulationTick() != before+1 {
			t.Fatalf("focus %v, want silence %v, peak sample %v, paused %v", x, silent, buf[len(buf)-6], g.sim.Paused())
		}
	}
	focus(1, false)
	focus(0, true)
	focus(1, false)
	if g.prefs.Master != 1 {
		t.Fatal("mute changed stored volume")
	}
	g.key(platform.KeyEscape)
	g.clickRow(2)
	g.clickRow(0)
	g.clickRow(5)
	g.key(platform.KeyEscape)
	g.key(platform.KeyEscape)
	g.key(platform.KeyEscape)
	focus(0, false)
}

func TestMenuAudioDevice(t *testing.T) {
	if withMenuAudio(nil) != nil {
		t.Fatal("disabled driver should stay disabled")
	}
	g, d := monitorGame(t)
	wrapped := g.output.Device.(*menuAudio)
	if _, measured := wrapped.Underruns(); measured {
		t.Fatal("unsupported underruns reported as measured")
	}
	g.clickRow(2)
	g.clickRow(0)
	g.clickRow(1)
	if err := wrapped.Reconfigure(a.Format{Rate: 44100, Channels: 2}); err != nil {
		t.Fatal(err)
	}
	var buf [128]float32
	d.render(buf[:])
	if buf != [128]float32{} || d.starts != 2 || d.closes != 1 {
		t.Fatal("stale preview after device recovery")
	}
	if n := testing.AllocsPerRun(100, func() {
		g.updateMenuAudio(true, menu.Audio, menu.Result{Preview: true, PreviewGain: .25})
		d.render(buf[:])
	}); n != 0 {
		t.Fatalf("preview allocated %g times", n)
	}
	var wg sync.WaitGroup
	wg.Go(func() {
		for range 1000 {
			d.render(buf[:])
		}
	})
	for i := range 1000 {
		g.updateMenuAudio(i%2 == 0, menu.Audio, menu.Result{Preview: true, PreviewGain: .5})
	}
	wg.Wait()
}
