package sound

import (
	"math"
	"testing"

	a "github.com/trogonengine/trogon/core/contracts/audio"
	audio "github.com/trogonengine/trogon/mixer"
	"github.com/trogonengine/waterworks/game/rooms"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
)

func TestEntryHum(t *testing.T) {
	entry, err := rooms.EntryLighting()
	if err != nil {
		t.Fatal(err)
	}
	if entry.Hum != [3]float32{-3, 1.2, 2.5} {
		t.Fatal("entry lamp", entry.Hum)
	}
	p := settings.Defaults("en")
	sim, err := session.New(42, p)
	if err != nil {
		t.Fatal(err)
	}
	defer sim.Close()
	m := audio.New(a.Format{Rate: 48000, Channels: 2}, 32)
	s := New(m)
	s.Update(sim, p)
	// Render well beyond one loop after each listener change. No other
	// sounds should be playing before the first input.
	energy := func(distance float32) float64 {
		pose := a.Pose{Position: entry.Hum}
		pose.Position[2] -= distance
		m.Submit(a.Command{Kind: a.Listener, Sound: a.Sound{Pose: pose}})
		pcm := make([]float32, 19200)
		m.Render(pcm)
		var sum float64
		for _, v := range pcm[len(pcm)/2:] {
			sum += float64(v * v)
		}
		return math.Sqrt(sum / float64(len(pcm)/2))
	}
	near, mid, far := energy(2), energy(5), energy(8)
	t.Logf("lamp RMS at 2/5/8 m %.6f %.6f %.6f", near, mid, far)
	if !(near > mid && mid > 0 && far == 0) || m.Dropped() != 0 {
		t.Fatal("unexpected hum attenuation or dropped audio")
	}
}
