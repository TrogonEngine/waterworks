package sound

import (
	"math"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	a "github.com/trogonengine/trogon/contracts/audio"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/waterworks/game/session"
)

const (
	trickleID = 10
	dripID    = 11
)

type water struct {
	drain                     uuid.UUID
	loop                      a.Sound
	drip                      *a.Clip
	lastDrip                  uint64
	loaded, playing, dripping bool
}

func newWater() water {
	id := uuid.MustParse("3b733a16-1888-599b-b883-7f0a2762dd2a")
	format := a.Format{Rate: 48000, Channels: 1}
	clip := &a.Clip{Format: format, PCM: make([]float32, 2*format.Rate), LoopEnd: 2 * format.Rate}
	drip := &a.Clip{Format: format, PCM: make([]float32, format.Rate/6)}
	// Small rising resonances over a continuous bed. Mix the tails that
	// cross the loop boundary into its head, including the noise filter.
	r := core.NewRand(0, 0, core.SystemKey("waterworks.trickle"), id)
	for i := range clip.PCM {
		v := (r.Float32() - .5) * .018
		clip.PCM[i] += v
		clip.PCM[(i+1)%clip.LoopEnd] += v
		clip.PCM[(i+4)%clip.LoopEnd] -= v
		clip.PCM[(i+5)%clip.LoopEnd] -= v
	}
	bubble := func(pcm []float32, offset, n int, hz, gain float64) {
		for i := range n {
			u := float64(i) / float64(n)
			decay := (1 - u) * (1 - u)
			env := 12 * u * decay * decay
			phase := 2 * math.Pi * hz * float64(i) / float64(format.Rate) * (1 + .35*u)
			pcm[(offset+i)%len(pcm)] += float32(gain * env * math.Sin(phase))
		}
	}
	for range 240 {
		bubble(clip.PCM, r.IntN(clip.LoopEnd), 900+r.IntN(1800), r.Range(480, 2550), r.Range(.018, .055))
	}
	bubble(drip.PCM, 0, len(drip.PCM), 780, .19)
	return water{drain: id, loop: a.Sound{Clip: clip, Bus: a.SFX, Spatial: true, Gain: 1, Near: 1, Far: 15}, drip: drip}
}

// Resolve the authored top face once per activation. A missing platform
// stays silent. Never keep a pointer into the streamed block slice.
func (w *water) update(sim *session.Session, listener a.Pose, send func(a.Command) bool) {
	if active := sim.SluiceActive(); w.loaded != active {
		w.loaded = active
		w.lastDrip = 0
		w.loop.Pose = a.Pose{}
		if active {
			for _, b := range sim.Blocks() {
				if b.ID == w.drain {
					top := b.Center.Add(b.Rotation.Rotate(mgl32.Vec3{0, b.Size[1] * .5, 0}))
					w.loop.Pose = a.Pose{Room: 1, Position: top}
					break
				}
			}
		}
	}
	delta := mgl32.Vec3(listener.Position).Sub(w.loop.Pose.Position)
	audible := w.loop.Pose.Room == 1 && delta.LenSqr() < w.loop.Far*w.loop.Far
	if !audible {
		if w.playing && send(a.Command{Kind: a.Stop, ID: trickleID}) {
			w.playing = false
		}
		if w.dripping && send(a.Command{Kind: a.Stop, ID: dripID}) {
			w.dripping = false
		}
		return
	}
	if !w.playing {
		w.playing = send(a.Command{Kind: a.Play, ID: trickleID, Sound: w.loop})
		if !w.playing {
			return
		}
	}
	// One independent draw per 200 ms slot, longer than a drop's tail.
	// No frame counter, listener-path history, or advancing random state.
	tick := sim.SimulationTick()
	if tick%12 != 0 || tick == w.lastDrip {
		return
	}
	r := core.NewRand(sim.Seed(), tick, core.SystemKey("waterworks.drip"), w.drain)
	if r.IntN(5) != 0 {
		return
	}
	drop := w.loop
	drop.Clip = w.drip
	drop.Gain = .55 + .45*r.Float32()
	if send(a.Command{Kind: a.Play, ID: dripID, Sound: drop}) {
		w.lastDrip = tick
		w.dripping = true
	}
}
