package roomview

import (
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/waterworks/game/autopilot"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
	"os"
	"testing"
)

func TestParticlesPresentationOnly(t *testing.T) {
	f, err := os.Open("../../../testdata/captures/steam.json")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	route, err := autopilot.Parse(f)
	if err != nil {
		t.Fatal(err)
	}
	var hashes []uint64
	for _, on := range []bool{false, true} {
		s, err := session.New(route.Seed, settings.Defaults("en"))
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		var packet gfx.FramePacket
		seen := map[int]bool{}
		pilot := autopilot.Pilot{Session: s, Step: func(frame session.Frame) error {
			if err := s.Step(frame); err != nil {
				return err
			}
			if !on {
				hashes = append(hashes, s.Hash())
				return nil
			}
			packet.Reset()
			appendParticles(&packet, s)
			seen[len(packet.Billboards)] = true
			if frame.Tick > uint64(len(hashes)) || hashes[frame.Tick-1] != s.Hash() {
				t.Fatal("diverged", frame.Tick)
			}
			return nil
		}}
		if err = pilot.Run(route, false); err != nil {
			t.Fatal(err)
		}
		if on {
			if !seen[60] || !seen[600] || !seen[900] || s.Tick() != uint64(len(hashes)) {
				t.Fatal(seen, s.Tick())
			}
			if a := testing.AllocsPerRun(100, func() { packet.Reset(); appendParticles(&packet, s) }); a != 0 {
				t.Fatal("allocations", a)
			}
			t.Log("matching ticks", s.Tick(), "counts", seen)
		}
	}
}
