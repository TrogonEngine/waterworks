package session_test

import (
	"encoding/binary"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/trogonengine/trogon/core/script"
	"github.com/trogonengine/waterworks/game/autopilot"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
	"os"
)

func TestGalleryChase(t *testing.T) {
	f, err := os.Open("../../testdata/scenarios/refgame/gallery.json")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc, err := autopilot.Parse(f)
	if err != nil {
		t.Fatal(err)
	}
	s := start(t, settings.Defaults("en"))
	var last [4]uint64
	var changes [4]int
	pilot := autopilot.Pilot{Session: s, Step: func(f session.Frame) error {
		prev := s.Hall().Gallery
		if err := s.Step(f); err != nil {
			return err
		}
		g := s.Hall().Gallery
		for i, v := range g.Columns {
			if v == prev.Columns[i] {
				continue
			}
			if v != prev.Columns[i]+1 || f.Tick-last[i] < 20 || g.Dial[i] != session.Pattern(i) {
				t.Fatal("chase", i, f.Tick, prev, g)
			}
			last[i] = f.Tick
			changes[i]++
		}
		return nil
	}}
	if err := pilot.Run(sc, false); err != nil {
		t.Fatal(err)
	}
	if changes != [4]int{8, 8, 8, 8} {
		t.Fatal(changes)
	}
}
func TestGalleryScriptStress(t *testing.T) {
	t.Run("refgame.stress.scripts", func(t *testing.T) {
		var marker [5000]bool
		sched := script.New(func(u uuid.UUID) bool { return int(binary.BigEndian.Uint32(u[:4])) <= len(marker) })
		defer sched.Close()
		for i := range marker {
			var id uuid.UUID
			binary.BigEndian.PutUint32(id[:4], uint32(i+1))
			sched.Start(id, "gallery.flicker", func(c *script.Ctx) {
				for {
					marker[i] = !marker[i]
					c.WaitTicks(20)
				}
			})
		}
		sched.Tick(1)
		var samples [300]time.Duration
		for i := range samples {
			start := time.Now()
			sched.Tick(uint64(i + 2))
			samples[i] = time.Since(start)
		}
		if sched.Len() != len(marker) {
			t.Fatal(sched.Len())
		}
		for i, on := range marker {
			if on {
				t.Fatal("incorrect phase", i)
			}
		}
		slices.Sort(samples[:])
		t.Log("5000 live, p99", samples[296])
	})
}
