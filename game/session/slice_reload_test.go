package session_test

import (
	"os"
	"testing"

	"github.com/trogonengine/waterworks/game/autopilot"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
)

func TestSliceReloadTwice(t *testing.T) {
	f, err := os.Open("../../testdata/scenarios/refgame/slice.json")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc, err := autopilot.Parse(f)
	if err != nil {
		t.Fatal(err)
	}
	p := settings.Defaults("en")
	open := func() *session.Session {
		s, err := session.NewStreaming(sc.Seed, p)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := s.Close(); err != nil {
				t.Error(err)
			}
		})
		return s
	}
	base, variant := open(), open()
	baseline := autopilot.Offline(base, base.Step)
	reloading := autopilot.Offline(variant, variant.Step)
	var opened, carried bool
	pilot := autopilot.Pilot{Session: base, Step: func(frame session.Frame) error {
		if err := baseline.Step(frame); err != nil {
			return err
		}
		if err := reloading.Step(frame); err != nil {
			return err
		}
		h := base.Hall()
		if (!opened && base.SluiceActive() && h.Door > 0 && h.Door < 60) || (!carried && h.Carrying) {
			opened = opened || (h.Door > 0 && h.Door < 60)
			carried = h.Carrying
			for _, name := range sc.Rooms {
				n, err := variant.CycleBodiesForTest(name)
				if err != nil {
					return err
				}
				t.Logf("tick=%d room=%s bodies=%d door=%d carrying=%t", frame.Tick, name, n, h.Door, h.Carrying)
				if variant.Hash() != base.Hash() {
					t.Fatalf("hash changed reloading %s at tick %d", name, frame.Tick)
				}
			}
		}
		if variant.Hash() != base.Hash() || variant.Hall() != h {
			t.Fatalf("divergence at tick %d", frame.Tick)
		}
		return nil
	}}
	if err := pilot.Run(sc, false); err != nil {
		t.Fatal(err)
	}
	if !opened || !carried || !variant.Hall().Pumps || len(sc.Rooms) != 3 {
		t.Fatal("incomplete slice")
	}
	t.Logf("ticks=%d hash=%016x", variant.Tick(), variant.Hash())
}
