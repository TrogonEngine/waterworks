package sound

import (
	"math"
	"os"
	"strings"
	"testing"

	a "github.com/trogonengine/trogon/core/contracts/audio"
	"github.com/trogonengine/waterworks/game/autopilot"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
)

type cueOutput struct {
	a.Output
	click, hiss bool
	clip        *a.Clip // of the click voice
}

func (o *cueOutput) Submit(c a.Command) bool {
	if c.Kind == a.Play {
		o.click = o.click || c.ID == 4
		o.hiss = o.hiss || c.ID == 5
		if c.ID == 4 {
			o.clip = c.Sound.Clip
		}
	}
	return true
}

func TestSoundCaptions(t *testing.T) {
	seen := map[string]int{}
	for _, route := range []string{"maps", "store", "decoys", "foreman", "finale"} {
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
			out.click, out.hiss, out.clip = false, false, nil
			scene.Update(s, p)
			cues := Changes(before, s.Hall())
			key := cues.Caption()
			if (key != "") != (out.click || out.hiss) || (key == "hud.reset") != out.hiss {
				t.Fatalf("%s tick %d: caption %q, click %t hiss %t", route, s.Tick(), key, out.click, out.hiss)
			}
			// Bottles clink; every other mechanism clicks.
			if out.click && (out.clip == scene.clink) != strings.HasPrefix(cues.Click, "hud.sample") {
				t.Fatalf("%s tick %d: %s played the wrong sound", route, s.Tick(), cues.Click)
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
		"hud.reset", "hud.valveClick", "hud.gateOpen", "hud.boardLit", "hud.sealOpens", "hud.sealShut",
		"hud.sampleRejected", "hud.sampleReturned",
		"hud.depotSwitch", "hud.tendersAwake", "hud.crankTaken", "hud.waterRises", "hud.waterFull",
	} {
		if seen[key] == 0 {
			t.Errorf("missing %s", key)
		}
	}
	if seen["hud.reset"] != 1 || seen["hud.pumpsStart"] != 3 {
		t.Error("expected one hiss on the map route and a pump start on the first three routes")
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

// A bottle must not sound like a switch: the clink sits above 2 kHz and
// rings longer than the click, which stays below 1.2 kHz.
func TestClinkDiffersFromClick(t *testing.T) {
	scene := New(&cueOutput{})
	pitch := func(c *a.Clip) (hz float64, ring float64) {
		crossings, peak, last := 0, float32(0), 0
		for i := 1; i < len(c.PCM); i++ {
			if (c.PCM[i-1] < 0) != (c.PCM[i] < 0) {
				crossings++
			}
			peak = max(peak, abs32(c.PCM[i]))
		}
		for i, v := range c.PCM {
			if abs32(v) > peak/10 {
				last = i
			}
		}
		rate := float64(c.Format.Rate)
		return float64(crossings) / 2 / (float64(len(c.PCM)) / rate), float64(last) / rate
	}
	clickHz, clickRing := pitch(scene.click)
	clinkHz, clinkRing := pitch(scene.clink)
	t.Logf("click %.0f Hz, -20 dB after %.0f ms; clink %.0f Hz, after %.0f ms", clickHz, clickRing*1000, clinkHz, clinkRing*1000)
	if clickHz > 1200 || clinkHz < 2000 || clinkRing < 2*clickRing {
		t.Fatal("the clink is not distinct from the click")
	}
}

func abs32(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

// The outflow's loop must be audible, unclipped and without a click at its
// seam, and it plays only while the water rises.
func TestOutflow(t *testing.T) {
	clip := newWater().outflow.Clip
	pcm := clip.PCM[:clip.LoopEnd]
	var peak, step float32
	var power float64
	for i, v := range pcm {
		peak = max(peak, v, -v)
		power += float64(v) * float64(v)
		if i > 0 {
			step = max(step, pcm[i]-pcm[i-1], pcm[i-1]-pcm[i])
		}
	}
	rms := math.Sqrt(power / float64(len(pcm)))
	seam := pcm[0] - pcm[len(pcm)-1]
	t.Logf("peak %.3f, rms %.3f, seam %.4f, largest step %.4f", peak, rms, seam, step)
	if peak >= 1 || rms < .05 || max(seam, -seam) > step {
		t.Error("the loop clips, is silent or clicks")
	}
}
