package sound

import (
	"os"
	"testing"

	a "github.com/trogonengine/trogon/contracts/audio"
	"github.com/trogonengine/waterworks/game/autopilot"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
)

type cueOutput struct {
	a.Output
	click, hiss bool
}

func (o *cueOutput) Submit(c a.Command) bool {
	if c.Kind == a.Play {
		o.click = o.click || c.ID == 4
		o.hiss = o.hiss || c.ID == 5
	}
	return true
}

func TestSoundCaptions(t *testing.T) {
	seen := map[string]int{}
	for _, route := range []string{"maps", "store"} {
		p := settings.Defaults("en")
		s, err := session.NewStreaming(42, p)
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		f, err := os.Open("../../testdata/scenarios/refgame/" + route + ".json")
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		sc, err := autopilot.Parse(f)
		if err != nil {
			t.Fatal(err)
		}
		out := &cueOutput{}
		scene := New(out)
		pilot := autopilot.Offline(s, func(frame session.Frame) error {
			before := s.Hall()
			if err := s.Step(frame); err != nil {
				return err
			}
			out.click, out.hiss = false, false
			scene.Update(s, p)
			key := Changes(before, s.Hall()).Caption()
			if (key != "") != (out.click || out.hiss) || (key == "hud.reset") != out.hiss {
				t.Fatalf("%s tick %d: caption %q, click %t hiss %t", route, s.Tick(), key, out.click, out.hiss)
			}
			if key != "" {
				seen[key]++
			}
			return nil
		})
		if err := pilot.Run(sc, false); err != nil {
			t.Fatal(err)
		}
	}
	t.Log(seen)
	for _, key := range []string{
		"hud.breakerClick", "hud.plateDown", "hud.plateUp", "hud.fuseTaken", "hud.pumpsStart",
		"hud.sampleTaken", "hud.sampleAnalysed", "hud.switchClick", "hud.relays", "hud.galleryOpen",
		"hud.reset", "hud.valveClick", "hud.gateOpen",
	} {
		if seen[key] == 0 {
			t.Errorf("missing %s", key)
		}
	}
	if seen["hud.reset"] != 1 || seen["hud.pumpsStart"] != 2 {
		t.Error("expected one hiss on the map route and a pump start on both routes")
	}
}

func TestSoundCueEdges(t *testing.T) {
	h := session.Hall{Carrying: true}
	if Changes(h, session.Hall{}).Caption() != "hud.fuseDropped" {
		t.Fatal("dropped fuse")
	}
	h = session.Hall{Valves: session.Valves{Progress: 1}}
	reset := session.Hall{Valves: session.Valves{Reset: 90}}
	c := Changes(h, reset)
	if !c.Hiss || c.Click == "" || c.Caption() != "hud.reset" {
		t.Fatal("reset must override simultaneous valve click")
	}
	if Changes(reset, reset) != (Cues{}) {
		t.Fatal("repeated cue")
	}
}
