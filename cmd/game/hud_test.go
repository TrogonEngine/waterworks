package main

import (
	"os"
	"testing"

	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/core/contracts/ui"
	"github.com/trogonengine/waterworks/game/autopilot"
	"github.com/trogonengine/waterworks/game/session"
	menu "github.com/trogonengine/waterworks/game/ui"
)

func TestHUDIntroduction(t *testing.T) {
	g := newNullGame(t, "pt-BR")
	g.key(platform.KeyEnter)
	g.expectHUD("hud.breaker", 0)
	p := g.host.Packet
	if p.Fade != 255 {
		t.Fatal("HUD should fade in from the scene", p.Fade)
	}
	first := g.hud.Composite(&p)
	for i := 1; i <= 12; i++ {
		g.step()
		next := g.host.Packet
		if next.Fade >= p.Fade || g.hud.Composite(&next) != first {
			t.Fatal("fade re-upload or stalled at", i, next.Fade)
		}
		p = next
	}
	if p.Fade != 0 {
		t.Fatal("HUD did not finish fading", p.Fade)
	}
	g.continueSpeech(session.TenderGreeting)
	g.step()
	if g.host.Packet.Subtitle == 0 {
		t.Fatal("subtitle missing")
	}
	g.key(platform.KeyEscape)
	for range 245 {
		g.step()
	}
	if g.host.Packet.HasHUD() {
		t.Fatal("HUD leaked into modal pause")
	}
	g.key(platform.KeyEscape)
	if g.host.Packet.Subtitle != g.hud.ID("dialogue.greeting") {
		t.Fatal("pause consumed subtitle time")
	}
}

func TestHUDMapDoor(t *testing.T) {
	for _, lang := range []string{"en", "pt-BR"} {
		t.Run(lang, func(t *testing.T) {
			g := newNullGame(t, lang)
			g.key(platform.KeyEnter)
			g.walkTo("socket")
			pilot := autopilot.Offline(g.sim, g.sim.Step)
			if err := pilot.Interact(); err != nil {
				t.Fatal(err)
			}
			for _, pt := range [][2]float32{{-10.6, -30}, {-10.6, -43}} {
				if err := pilot.Walk(pt[0], pt[1], true, 400); err != nil {
					t.Fatal(err)
				}
			}
			g.prepareUI()
			g.host.ShowPacket(&g.screen)
			p := g.host.Packet
			if !g.sim.MapGateLocked() || p.Caption != g.hud.ID("hud.mapsLocked") || p.Caption == 0 || p.Objective != g.hud.ID("hud.running") || p.Prompt != 0 || p.Carried != 0 {
				t.Fatal("missing independent warning at locked door", g.sim.Position(), p.Caption, p.Objective, p.Prompt, p.Carried)
			}
			if err := pilot.Walk(-10.6, -39, true, 180); err != nil {
				t.Fatal(err)
			}
			g.prepareUI()
			g.host.ShowPacket(&g.screen)
			if g.host.Packet.Caption != 0 {
				t.Fatal("door warning persisted after leaving")
			}
		})
	}
}

func TestHUDSampleRoute(t *testing.T) {
	f, err := os.Open("../../testdata/scenarios/refgame/store.json")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc, err := autopilot.Parse(f)
	if err != nil {
		t.Fatal(err)
	}
	g := newNullGame(t, "pt-BR")
	g.key(platform.KeyEnter)
	pilot := autopilot.Offline(g.sim, g.sim.Step)
	check := func(objective, prompt string, icon ui.IconID) {
		t.Helper()
		g.prepareUI()
		p := &g.screen
		if g.err != nil || p.Objective == 0 || p.Objective != g.hud.ID(objective) ||
			(prompt != "") != (p.Prompt != 0) || p.Prompt != g.hud.ID(prompt) ||
			p.Carried != icon {
			t.Errorf("at %v want %q/%q icon=%d, got %d/%d icon=%d err=%v", g.sim.Position(), objective, prompt, icon, p.Objective, p.Prompt, p.Carried, g.err)
		}
	}
	var route []autopilot.Step
	for i, step := range sc.Steps {
		if step.Assert == "sample" {
			for j := i - 1; j >= 0 && sc.Steps[j].Walk != nil; j-- {
				route = sc.Steps[j : i+1]
			}
		}
		if step.Interact && g.sim.Hall().Store.Carry == g.sim.SampleID() && g.sim.Inventory() != nil {
			check("hud.deliver", "hud.analyse", menu.SampleIcon)
		}
		part := sc
		part.Steps = sc.Steps[i : i+1]
		if err := pilot.Run(part, false); err != nil {
			t.Fatal(err)
		}
		switch step.Assert {
		case "sample":
			check("hud.store", "hud.takeSample", 0)
		case "bottle":
			// Still at the shelf, the bottle can go back to its place.
			prompt := ""
			if g.sim.NearSample() {
				prompt = "hud.returnSample"
			}
			check("hud.deliver", prompt, menu.SampleIcon)
		}
	}
	if len(route) == 0 || !g.sim.Hall().Store.Analysed {
		t.Fatal("missing sample route")
	}
	check("hud.analysed", "", 0)
	// Return to the original shelf. The same location no longer offers a sample.
	sc.Steps = route
	if err := pilot.Run(sc, false); err != nil {
		t.Fatal(err)
	}
	check("hud.analysed", "", 0)
}
