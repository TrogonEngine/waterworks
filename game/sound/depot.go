package sound

import (
	"math"

	a "github.com/trogonengine/trogon/core/contracts/audio"
	"github.com/trogonengine/waterworks/game/session"
)

// DepotRoom is the depot's room in the mixer's door graph.
const DepotRoom = 6

// TenderVoice is the voice ID of tender i's hum; its wake chirp is
// TenderVoice(i) + session.DepotTenders.
func TenderVoice(i int) uint32 { return 100 + uint32(i) }

// depot holds the tender hums and the chirps of the wake wave.
type depot struct {
	hum   [3]*a.Clip
	chirp [5]*a.Clip
	state [session.DepotTenders]session.TenderState
}

func newDepot() depot {
	var d depot
	// Three hum pitches with integral periods in a half-second loop.
	for i, hz := range []float64{150, 166, 184} {
		c := &a.Clip{Format: a.Format{Rate: 48000, Channels: 1}, PCM: make([]float32, 24000), LoopEnd: 24000}
		for j := range c.PCM {
			t := 2 * math.Pi * float64(j) / 48000
			c.PCM[j] = float32(.05*math.Sin(hz*t) + .02*math.Sin(2*hz*t) + .008*math.Sin(3*hz*t)*math.Sin(2*t))
		}
		d.hum[i] = c
	}
	// The wave is a rising chord: each chirp rises from a step of a major
	// pentatonic scale, so neighbours climb together.
	for i, hz := range []float64{523, 587, 659, 784, 880} {
		c := &a.Clip{Format: a.Format{Rate: 48000, Channels: 1}, PCM: make([]float32, 7200)}
		for j := range c.PCM {
			t := float64(j) / 48000
			c.PCM[j] = float32(.16 * math.Exp(-14*t) * math.Sin(2*math.Pi*hz*(t+1.5*t*t)) * min(1, t*2400))
		}
		d.chirp[i] = c
	}
	return d
}

// TenderHum is tender i's positional loop.
func (d *depot) TenderHum(sim *session.Session, i int) a.Sound {
	p := sim.DepotTenderPosition(i)
	p[1] += .9
	return a.Sound{Clip: d.hum[i%3], Bus: a.SFX, Spatial: true, Pose: a.Pose{Position: p, Room: DepotRoom}, Gain: .7, Near: 1, Far: 14}
}

func (d *depot) update(sim *session.Session, send func(a.Command) bool) {
	if !sim.DepotLoaded() {
		return
	}
	dep := sim.Depot()
	for i, t := range dep.Tenders {
		was := d.state[i]
		if t.State == was {
			if i == 0 && t.State == session.TenderAwake && sim.ForemanMoving() {
				send(a.Command{Kind: a.Move, ID: TenderVoice(0), Sound: d.TenderHum(sim, 0)})
			}
			continue
		}
		ok := true
		if was == session.TenderDormant {
			p := sim.DepotTenderPosition(i)
			p[1] += 1.1
			ok = send(a.Command{Kind: a.Play, ID: TenderVoice(i) + session.DepotTenders, Sound: a.Sound{Clip: d.chirp[i%5], Bus: a.SFX, Spatial: true, Pose: a.Pose{Position: p, Room: DepotRoom}, Gain: .45, Near: 1.5, Far: 18, Priority: 1}})
		}
		if t.State == session.TenderAwake {
			ok = ok && send(a.Command{Kind: a.Play, ID: TenderVoice(i), Sound: d.TenderHum(sim, i)})
		}
		if ok {
			d.state[i] = t.State
		}
	}
}
