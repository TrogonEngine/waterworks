package main

import (
	"fmt"
	"image"

	"github.com/trogonengine/trogon/core/contracts/ui"
	"github.com/trogonengine/waterworks/game/session"
	menu "github.com/trogonengine/waterworks/game/ui"
)

// These cues follow the simulation clock. Pausing a game must not use up
// the remaining time to read a line, even if presentation keeps running.
type hudCue struct {
	key   string
	start uint64
}

func (c *client) continueSpeech(line session.TenderLine) {
	switch line {
	case session.TenderGreeting:
		c.speech = hudCue{"dialogue.greeting", c.sim.SimulationTick()}
	case session.TenderCode:
		c.speech = hudCue{"hud.store", c.sim.SimulationTick()}
	}
}

// The objective survives an interaction prompt. In particular the sample
// code and the identity of a carried item are still visible at a target.
func (c *client) prepareHUD() {
	s := c.sim
	h := s.Hall()
	target := s.Target()
	feet := s.Position()
	// Any carried bottle may be the sample as far as the player knows.
	hasSample := s.Carried() >= 0
	objective, prompt, caption := "hud.breaker", "", ""
	switch {
	case s.LoadingIndicator():
		objective = "hud.loading"
	case h.Valves.Progress == 3:
		objective = "hud.depot"
	case feet[2] < -44.4:
		objective = "hud.maps"
	case h.Store.Analysed:
		objective = "hud.analysed"
	case hasSample:
		objective = "hud.deliver"
	case feet[0] > 10 && h.Pumps:
		objective = "hud.store"
	case h.Gallery.Solved():
		objective = "hud.solved"
	case feet[0] < -12.2:
		objective = "hud.gallery"
	case h.Pumps:
		objective = "hud.running"
	case h.Carrying:
		objective = "hud.socket"
	case h.Powered && feet[2] < -4.2:
		objective = "hud.fuse"
	case h.Powered:
		objective = "hud.north"
	}
	switch {
	case s.AtBook():
		prompt = "hud.book"
	case s.Valve() >= 0:
		prompt = "hud.valve"
	case target == session.Sample:
		prompt = "hud.takeSample"
	case target == session.Analyser:
		prompt = "hud.analyse"
	case target == session.Shelf:
		prompt = "hud.returnSample"
	case s.Board() >= 0:
		prompt = "hud.dial"
	case target == session.Socket:
		prompt = "hud.insert"
	case target == session.Fuse:
		prompt = "hud.pickup"
	case s.CanPull():
		prompt = "hud.lever"
	}
	t := s.SimulationTick()
	switch {
	case s.MapGateLocked():
		caption = "hud.mapsLocked"
	case h.Valves.Reset > 0:
		caption = "hud.reset"
	case c.prefs.Captions && t >= c.caption.start && t-c.caption.start < 120:
		caption = c.caption.key
	}
	var subtitle string
	if t >= c.speech.start && t-c.speech.start < 4*60 && c.speech.key != objective {
		subtitle = c.speech.key
	}
	id := func(key string) ui.StringID {
		if key == "" {
			return 0
		}
		n := c.hud.Variant(key, int(c.prompts.Device))
		if n == 0 {
			c.fail(fmt.Errorf("unknown HUD text %q", key))
		}
		return n
	}
	c.screen = ui.Packet{
		Objective: id(objective), Prompt: id(prompt), Subtitle: id(subtitle), Caption: id(caption),
	}
	if h.Carrying {
		c.screen.Carried = menu.FuseIcon
	} else if hasSample {
		c.screen.Carried = menu.SampleIcon
	}
	if t < fadeTicks && !c.prefs.ReducedMotion {
		c.screen.Fade = uint8((fadeTicks - t) * 255 / fadeTicks)
	}
}

const fadeTicks = 12

// The modal panel owns input immediately. Fade the last rendered HUD
// underneath it on the input clock, since the simulation is now paused.
// The compositor retains this surface until the next HUD composition.
type hudExit struct {
	surface *image.RGBA
	tick    uint64
	fade    uint8
}

func (c *client) renderHUD() (*image.RGBA, uint8) {
	if c.screen.HasHUD() {
		c.exit = hudExit{c.hud.Composite(&c.screen), c.sim.Tick(), c.screen.Fade}
		return c.exit.surface, c.exit.fade
	}
	if c.exit.surface != nil {
		elapsed := c.sim.Tick() - c.exit.tick
		if elapsed <= fadeTicks && !c.prefs.ReducedMotion {
			return c.exit.surface, c.exit.fade + uint8(uint64(255-c.exit.fade)*elapsed/fadeTicks)
		}
		c.exit = hudExit{}
	}
	return nil, 0
}
