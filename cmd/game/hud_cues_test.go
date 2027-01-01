package main

import (
	"testing"

	"github.com/trogonengine/trogon/core/contracts/platform"
	menu "github.com/trogonengine/waterworks/game/ui"
)

func TestHUDFadeOut(t *testing.T) {
	g := newNullGame(t, "en")
	g.key(platform.KeyEnter)
	for range 6 {
		g.step()
	}
	// Interrupt the fade-in. Pausing must never brighten the HUD first.
	surface, previous := g.renderHUD()
	if surface == nil || previous == 0 || previous == 255 {
		t.Fatal("expected partially visible HUD")
	}
	frozen := g.sim.SimulationTick()
	g.key(platform.KeyEscape)
	for i := 1; i <= 12; i++ {
		g.expect(menu.Paused, "pause.resume", 5)
		img, fade := g.renderHUD()
		if img != surface || fade <= previous || g.sim.SimulationTick() != frozen {
			t.Fatalf("fade tick %d: %d -> %d", i, previous, fade)
		}
		previous = fade
		g.step()
	}
	if img, _ := g.renderHUD(); img != nil || previous != 255 {
		t.Fatal("stale HUD behind menu")
	}
	g.key(platform.KeyEscape)
	img, fade := g.renderHUD()
	if img == nil || fade != g.screen.Fade || fade == 255 {
		t.Fatal("did not restore current HUD on resume")
	}
	// Cancel a transition before it has finished.
	g.key(platform.KeyEscape)
	g.renderHUD()
	g.key(platform.KeyEnter)
	if img, fade := g.renderHUD(); img == nil || fade != g.screen.Fade {
		t.Fatal("resumed into an old fade")
	}
}

func TestHUDSoundCaptions(t *testing.T) {
	for _, lang := range []string{"en", "pt-BR"} {
		t.Run(lang, func(t *testing.T) {
			g := newNullGame(t, lang)
			g.key(platform.KeyEnter)
			g.walkTo("socket")
			for range 30 {
				g.step()
				if g.menu.Screen() == menu.Dialogue {
					break
				}
			}
			g.expect(menu.Dialogue, "dialogue.continue", 2)
			g.key(platform.KeyEnter)
			if g.host.Packet.Caption != 0 {
				t.Fatal("invented a pickup on resume")
			}
			g.key(platform.KeyE)
			start := g.sim.SimulationTick()
			id := g.hud.ID("hud.pumpsStart")
			p := g.host.Packet
			if g.sound != nil || id == 0 || p.Caption != id || p.Subtitle != g.hud.ID("dialogue.greeting") || p.Objective != g.hud.ID("hud.running") {
				t.Fatal("expected independent pump caption with no audio device")
			}
			g.step()
			g.expect(menu.Dialogue, "dialogue.continue", 3)
			for range 150 {
				g.step()
			}
			g.key(platform.KeyEnter)
			for i := uint64(1); i < 120; i++ {
				if g.sim.SimulationTick() != start+i || g.host.Packet.Caption != id {
					t.Fatal("lost pump caption", i)
				}
				g.step()
			}
			if g.host.Packet.Caption != 0 || g.host.Packet.Subtitle == 0 {
				t.Fatal("pump loop extended its caption or erased a subtitle")
			}
		})
	}
}
