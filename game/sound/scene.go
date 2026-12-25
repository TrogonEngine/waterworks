// Package sound translates completed Waterworks ticks into audio commands.
// No callback ever reads the world or affects the simulation clock.
package sound

import (
	"math"

	a "github.com/trogonengine/trogon/core/contracts/audio"
	"github.com/trogonengine/waterworks/game/rooms"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
)

type Scene struct {
	edges       [6]uint8
	out         a.Output
	pump        [3]*a.Clip
	water       water
	depot       depot
	hum         a.Sound
	humming     bool
	click, hiss *a.Clip
	clink       *a.Clip // glass: a bottle taken, put back or handed over
	step        [2]*a.Clip
	lastStep    uint64
	active      [3]bool
	paused      bool
	levels      [a.Buses]float32
	last        session.Hall
	started     bool // last holds a tick's state
}

// Generate mono loops with integral periods until authored assets arrive.
func New(out a.Output) *Scene {
	s := &Scene{out: out, water: newWater(), depot: newDepot()}
	if entry, err := rooms.EntryLighting(); err == nil {
		// A tenth of a second holds twelve complete cycles at 120 Hz.
		clip := &a.Clip{Format: a.Format{Rate: 48000, Channels: 1}, PCM: make([]float32, 4800), LoopEnd: 4800}
		for i := range clip.PCM {
			t := 2 * math.Pi * 120 * float64(i) / 48000
			clip.PCM[i] = float32(.025*math.Sin(t) + .006*math.Sin(2*t))
		}
		s.hum = a.Sound{Clip: clip, Bus: a.SFX, Spatial: true, Pose: a.Pose{Position: entry.Hum}, Gain: 1, Near: 2, Far: 8}
	}
	for i, hz := range []float64{72, 90, 108} {
		c := &a.Clip{Format: a.Format{Rate: 48000, Channels: 1}, PCM: make([]float32, 48000), LoopEnd: 48000}
		for j := range c.PCM {
			t := 2 * math.Pi * float64(j) / 48000
			c.PCM[j] = float32((.09*math.Sin(hz*t) + .035*math.Sin(2*hz*t) + .018*math.Sin(5*hz*t) + .003*math.Sin(30*hz*t)) * (1 + .15*math.Cos(4*t)))
		}
		s.pump[i] = c
	}
	s.click = &a.Clip{Format: a.Format{Rate: 48000, Channels: 1}, PCM: make([]float32, 7200)}
	for i := range s.click.PCM {
		t := float64(i) / 48000
		s.click.PCM[i] = float32(.25 * math.Exp(-45*t) * math.Sin(2*math.Pi*(960-1600*t)*t))
	}
	// Struck glass: inharmonic partials from 2.3 to 7.9 kHz that ring for
	// about a third of a second, well apart from the click's falling chirp.
	s.clink = &a.Clip{Format: a.Format{Rate: 48000, Channels: 1}, PCM: make([]float32, 19200)}
	for i := range s.clink.PCM {
		t := float64(i) / 48000
		v := 0.
		for _, p := range [...]struct{ hz, gain, decay float64 }{{2310, .11, 14}, {3870, .08, 18}, {5560, .05, 24}, {7930, .03, 32}} {
			v += p.gain * math.Exp(-p.decay*t) * math.Sin(2*math.Pi*p.hz*t)
		}
		s.clink.PCM[i] = float32(v * min(1, t*4800))
	}
	s.hiss = &a.Clip{Format: a.Format{Rate: 48000, Channels: 1}, PCM: make([]float32, 21600)}
	// A short high-passed burst for an incorrect valve sequence.
	var noise uint32 = 1
	var previous float32
	for i := range s.hiss.PCM {
		noise = noise*1664525 + 1013904223
		sample := float32(int32(noise)) / 2147483648
		s.hiss.PCM[i] = .12 * (sample - previous) * float32(math.Exp(-float64(i)/5600))
		previous = sample
	}
	for side := range s.step {
		clip := &a.Clip{Format: a.Format{Rate: 48000, Channels: 1}, PCM: make([]float32, 5760)}
		for i := range clip.PCM {
			t := float64(i) / 48000
			clip.PCM[i] = float32(.18*math.Exp(-36*t)*math.Sin(2*math.Pi*(112+float64(side)*7)*t)) + .28*s.hiss.PCM[i]
		}
		s.step[side] = clip
	}
	return s
}
func Listener(sim *session.Session) a.Pose {
	p := sim.Position()
	p[1] += 1.6
	yaw, _ := sim.Angles()
	var room uint8
	if p[2] < -46.5 && p[0] > -4.2 {
		room = DepotRoom
	} else if p[0] >= 16.1 {
		room = 5
	} else if p[0] > 12.1 {
		room = 4
	} else if p[0] < -12.1 {
		room = 3
	} else if p[2] < -24.4 {
		room = 2
	} else if p[2] < -4 {
		room = 1
	}
	return a.Pose{Position: p, Yaw: yaw, Room: room}
}
func (s *Scene) pumpSound(i int) a.Sound {
	return a.Sound{Clip: s.pump[i], Bus: a.SFX, Spatial: true, Pose: a.Pose{Position: rooms.PumpPosition(i), Room: 2}, Gain: 1, Near: 2, Far: 25}
}
func (s *Scene) Update(sim *session.Session, p settings.Preferences) {
	tick := sim.Tick()
	send := func(c a.Command) bool { c.Tick = tick; return s.out.Submit(c) }
	h := sim.Hall()
	for i, edge := range [...]struct {
		from, to uint8
		closed   bool
	}{
		{0, 1, h.Door < 60}, {1, 2, false}, {2, 3, h.Gallery.Gate < 60}, {2, 4, h.Store.Doors[0] < 30}, {4, 5, h.Store.Doors[1] < 30},
		{2, DepotRoom, h.Valves.Gate < 60},
	} {
		state := uint8(1)
		if edge.closed {
			state = 2
		}
		if s.edges[i] != state && send(a.Command{Kind: a.Door, From: edge.from, To: edge.to, Closed: edge.closed}) {
			s.edges[i] = state
		}
	}
	if levels := ([a.Buses]float32{p.Master, p.Music, p.SFX, p.Voice, p.UI}); s.levels != levels && send(a.Command{Kind: a.Levels, Gains: levels}) {
		s.levels = levels
	}
	if sim.Paused() != s.paused && send(a.Command{Kind: a.Pause, Paused: sim.Paused()}) {
		s.paused = sim.Paused()
	}
	if s.paused {
		return
	}
	listener := Listener(sim)
	send(a.Command{Kind: a.Listener, Sound: a.Sound{Pose: listener}})
	s.water.update(sim, listener, send)
	s.depot.update(sim, send)
	// Let the sound carry through the open door until the actual cutoff.
	var distance2 float32
	for i, v := range listener.Position {
		d := v - s.hum.Pose.Position[i]
		distance2 += d * d
	}
	if audible := distance2 < s.hum.Far*s.hum.Far; audible != s.humming {
		cmd := a.Command{Kind: a.Stop, ID: 8}
		if audible {
			cmd.Kind, cmd.Sound = a.Play, s.hum
		}
		if send(cmd) {
			s.humming = audible
		}
	}
	for i, active := range s.active {
		if h.Pumps == active {
			continue
		}
		c := a.Command{Kind: a.Stop, ID: uint32(i + 1)}
		if h.Pumps {
			c.Kind = a.Play
			c.Sound = s.pumpSound(i)
		}
		if send(c) {
			s.active[i] = h.Pumps
		}
	}
	if side := h.Motion.Footstep; side != 0 && sim.SimulationTick() != s.lastStep {
		if send(a.Command{Kind: a.Play, ID: 5 + uint32(side), Sound: a.Sound{Clip: s.step[side-1], Bus: a.SFX, Gain: .32}}) {
			s.lastStep = sim.SimulationTick()
		}
	}
	if !s.started { // a loaded save's progress is not news
		s.started, s.last = true, h
	}
	cues := Changes(s.last, h)
	if cues.Hiss {
		send(a.Command{Kind: a.Play, ID: 5, Sound: a.Sound{Clip: s.hiss, Bus: a.SFX, Gain: .7, Priority: 2}})
	}
	if cues.Click != "" {
		clip := s.click
		if cues.Glass {
			clip = s.clink
		}
		send(a.Command{Kind: a.Play, ID: 4, Sound: a.Sound{Clip: clip, Bus: a.SFX, Gain: .5, Priority: 2}})
	}
	s.last = h
}

// Close stops every voice the scene can have started and lifts its pause,
// so another session's scene starts from silence on the same output.
func (s *Scene) Close(tick uint64) {
	stop := func(id uint32) { s.out.Submit(a.Command{Tick: tick, Kind: a.Stop, ID: id}) }
	for id := uint32(1); id <= 8; id++ {
		stop(id)
	}
	stop(trickleID)
	stop(dripID)
	stop(outflowID)
	for i := range uint32(2 * session.DepotTenders) {
		stop(TenderVoice(0) + i)
	}
	s.out.Submit(a.Command{Tick: tick, Kind: a.Pause})
}
