package sound

import (
	"math"
	"os"
	"slices"
	"testing"

	a "github.com/trogonengine/trogon/core/contracts/audio"
	audio "github.com/trogonengine/trogon/mixer"
	"github.com/trogonengine/waterworks/game/autopilot"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
)

// Solo the drain from the normal route command stream, keeping listener
// changes and the same pause commands as the other voices.
type drainTrack struct {
	mixer  *audio.Mixer
	events []a.Command
}

func (d *drainTrack) Submit(c a.Command) bool {
	if c.ID == trickleID || c.ID == dripID {
		d.events = append(d.events, c)
	} else if c.Kind != a.Listener && c.Kind != a.Pause {
		return true
	}
	return d.mixer.Submit(c)
}

func stereoRMS(pcm []float32) (float64, float64) {
	var l, r float64
	for i := 0; i < len(pcm); i += 2 {
		l += float64(pcm[i] * pcm[i])
		r += float64(pcm[i+1] * pcm[i+1])
	}
	n := float64(len(pcm) / 2)
	return math.Sqrt(l / n), math.Sqrt(r / n)
}

func TestSluiceWater(t *testing.T) {
	p := settings.Defaults("en")
	s, err := session.NewStreaming(42, p)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	file, err := os.Open("../../testdata/scenarios/refgame/store.json")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	sc, err := autopilot.Parse(file)
	if err != nil {
		t.Fatal(err)
	}
	d := &drainTrack{mixer: audio.New(a.Format{Rate: 48000, Channels: 2}, 32)}
	scene := New(d)
	var frame [1600]float32
	var loads, unloads int
	active := false
	pilot := autopilot.Offline(s, func(f session.Frame) error {
		if err := s.Step(f); err != nil {
			return err
		}
		scene.Update(s, p)
		n := len(d.events)
		scene.Update(s, p)
		if len(d.events) != n {
			t.Fatal("duplicate water command at", s.Tick())
		}
		d.mixer.Render(frame[:])
		if active != s.SluiceActive() {
			active = s.SluiceActive()
			if active {
				loads++
			} else {
				unloads++
			}
		}
		if !active && (scene.water.playing || scene.water.loop.Pose.Room != 0) {
			t.Fatal("stale emitter after unload")
		}
		if s.Paused() && frame != [1600]float32{} {
			t.Fatal("audio continued during pause")
		}
		return nil
	})
	for _, step := range sc.Steps {
		part := sc
		part.Steps = []autopilot.Step{step}
		if err := pilot.Run(part, false); err != nil {
			t.Fatal(err)
		}
		if step.Assert != "fuse" {
			continue
		}
		if len(d.events) == 0 || d.events[0].ID != trickleID || d.events[0].Kind != a.Play {
			t.Fatal("missing water on approach")
		}
		snd := d.events[0].Sound
		pos := snd.Pose.Position
		if pos[0] != 2.25 || math.Abs(float64(pos[1])+3.7) > 1e-5 || pos[2] != -22.7 || snd.Pose.Room != 1 || snd.Bus != a.SFX || !snd.Spatial || snd.Near != 1 || snd.Far != 15 {
			t.Fatal("wrong drain source", snd)
		}
		checkTrickle(t, snd)
		for _, yaw := range []float32{0, math.Pi} {
			if err := pilot.Face(yaw); err != nil {
				t.Fatal(err)
			}
			l, r := stereoRMS(frame[:])
			t.Logf("at fuse yaw %.3f L %.6f R %.6f", yaw, l, r)
			if yaw == 0 && !(r > l*2) || yaw != 0 && !(l > r*2) {
				t.Fatal("wrong pan")
			}
		}
		if err := pilot.Face(0); err != nil {
			t.Fatal(err)
		}
		n := len(d.events)
		for _, cmd := range []session.Command{session.Pause, session.None, session.None, session.Resume} {
			if err := pilot.Step(session.Frame{Tick: s.Tick() + 1, Command: cmd}); err != nil {
				t.Fatal(err)
			}
		}
		if len(d.events) != n || frame == [1600]float32{} {
			t.Fatal("resume restarted or silenced the drain")
		}
		// Drain listener commands between iterations without advancing simulation.
		if n := testing.AllocsPerRun(100, func() { scene.Update(s, p); d.mixer.Render(frame[:0]) }); n != 0 {
			t.Fatal("allocations per update", n)
		}
	}
	var plays, stops, drops int
	for _, e := range d.events {
		switch {
		case e.ID == trickleID && e.Kind == a.Play:
			plays++
		case e.ID == trickleID && e.Kind == a.Stop:
			stops++
		case e.ID == dripID && e.Kind == a.Play:
			drops++
			if e.Sound.Clip.LoopEnd != 0 || e.Sound.Pose != d.events[0].Sound.Pose || !e.Sound.Spatial || e.Sound.Bus != a.SFX {
				t.Fatal("wrong drip", e)
			}
		}
	}
	t.Logf("loads %d unloads %d loop starts %d stops %d drops %d", loads, unloads, plays, stops, drops)
	if loads != 2 || unloads != 1 || plays != 2 || stops != 1 || drops == 0 || d.mixer.Dropped() != 0 {
		t.Fatal("unexpected voice or room lifecycle")
	}
}

func checkTrickle(t *testing.T, snd a.Sound) {
	t.Helper()
	c := snd.Clip
	if c.LoopStart != 0 || c.LoopEnd != len(c.PCM) || c.Format != (a.Format{Rate: 48000, Channels: 1}) {
		t.Fatal("invalid loop")
	}
	m := audio.New(a.Format{Rate: 48000, Channels: 2}, 32)
	m.Submit(a.Command{Kind: a.Play, ID: trickleID, Sound: snd})
	pcm := make([]float32, len(c.PCM)*2)
	level := func(dist float32) float64 {
		head := snd.Pose
		head.Position[2] += dist
		m.Submit(a.Command{Kind: a.Listener, Sound: a.Sound{Pose: head}})
		m.Render(pcm)
		v, _ := stereoRMS(pcm)
		return v
	}
	level(0)
	near := level(1)
	one := slices.Clone(pcm)
	if level(1) != near || !slices.Equal(one, pcm) {
		t.Fatal("loop did not repeat")
	}
	if math.Abs(float64(c.PCM[0]-c.PCM[len(c.PCM)-1])) > 2*near {
		t.Fatal("click across loop seam")
	}
	mid, edge, far := level(8), level(14.9), level(15)
	t.Logf("RMS at 1/8/14.9/15 m %.6f %.6f %.6f %.6f", near, mid, edge, far)
	if !(near > .005 && near > mid && mid > edge && edge > 0 && far == 0) || m.Dropped() != 0 {
		t.Fatal("invalid falloff")
	}
}

func TestWaterDripTiming(t *testing.T) {
	// Probe the same position with different input clocks and visit history.
	type event struct {
		tick uint64
		gain float32
	}
	run := func(seed uint64, late bool) []event {
		s, err := session.New(seed, settings.Defaults("en"))
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		if s.Seed() != seed {
			t.Fatal("wrong session seed")
		}
		w := newWater()
		var events []event
		send := func(c a.Command) bool {
			if c.Kind == a.Play && c.ID == dripID && s.SimulationTick() > 120 {
				events = append(events, event{s.SimulationTick(), c.Sound.Gain})
			}
			return true
		}
		step := func(cmd session.Command) {
			if err := s.Step(session.Frame{Tick: s.Tick() + 1, Command: cmd}); err != nil {
				t.Fatal(err)
			}
		}
		head := a.Pose{Position: [3]float32{2, -3, -22}, Room: 1}
		for i := 1; i <= 720; i++ {
			if late && i == 121 {
				step(session.Pause)
				step(session.None)
				step(session.Resume)
			} else {
				step(session.None)
			}
			if !late || i > 120 {
				w.update(s, head, send)
			}
		}
		return events
	}
	first := run(42, false)
	if len(first) < 2 || !slices.Equal(first, run(42, true)) || slices.Equal(first, run(43, false)) {
		t.Fatal("drips must follow world seed and simulation tick", first)
	}
	for i, e := range first {
		if i > 0 && e.tick-first[i-1].tick < 12 {
			t.Fatal("overlapping drops")
		}
	}
	t.Logf("seed 42 ticks and gains: %v", first)
}

func TestWaterRetry(t *testing.T) {
	s, err := session.New(42, settings.Defaults("en"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	w := newWater()
	for _, test := range []struct {
		z    float32
		kind a.Kind
	}{{-22, a.Play}, {-7.7, a.Stop}} {
		n := 0
		// Reject the first attempt, then accept. No further sends should
		// be needed while the listener remains on the same side of 15 m.
		for range 4 {
			w.update(s, a.Pose{Position: [3]float32{2.25, -3.7, test.z}, Room: 1}, func(c a.Command) bool {
				if c.Kind != test.kind || c.ID != trickleID {
					t.Fatal("wrong retry", c)
				}
				n++
				return n > 1
			})
		}
		if n != 2 {
			t.Fatalf("kind %d: got %d submissions", test.kind, n)
		}
	}
}
