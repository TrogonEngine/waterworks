package main

import (
	"fmt"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/render"
	"github.com/trogonengine/trogon/text"
	"github.com/trogonengine/waterworks/assets/loc"
	"github.com/trogonengine/waterworks/game/input"
	"github.com/trogonengine/waterworks/game/settings"
	menu "github.com/trogonengine/waterworks/game/ui"
)

// The engine gains these controls one at a time. A row whose control the
// linked engine lacks is shown disabled, never as a switch that does
// nothing.
type (
	effectControl interface {
		SetEffects(shadows, ssao, bloom bool) error
	}
	scaleControl    interface{ SetResolutionScale(float32) error }
	exposureControl interface{ SetExposure(ev float32) error }

	fullscreenHost interface {
		SetFullscreen(bool)
		IsFullscreen() bool
	}
	// monitorControl goes fullscreen on the chosen monitor, or where the
	// window is when that one is gone.
	monitorControl interface {
		MonitorNames() []string
		SetFullscreenMonitor(name string) error
		SetFullscreen(bool) error
	}
	vsyncControl interface{ SetVSync(bool) error }
	capControl   interface{ SetMaxFPS(int) }
)

// menuCap is the most frames a second menus draw (§15.11).
const menuCap = 60

// findControls tells the menu which rows work.
func (c *client) findControls(r *render.Renderer) {
	f := &c.menu.Has
	_, f.Effects = any(r).(effectControl)
	_, f.Resolution = any(r).(scaleControl)
	_, f.Brightness = any(r).(exposureControl)
	_, f.Fullscreen = c.window.Host().(fullscreenHost)
	_, f.VSync = any(c.window).(vsyncControl)
	_, f.FrameCap = any(c.window).(capControl)
	if m, ok := any(c.window).(monitorControl); ok {
		c.menu.Monitors = m.MonitorNames()
	}
}

// applyVideo brings the renderer to the saved or tried picture settings.
func (c *client) applyVideo(r *render.Renderer) error {
	p := &c.prefs
	if c.videoRenderer != r || c.appliedAA != p.AntiAliasing {
		if err := r.SetAntiAliasing(render.AntiAliasing(p.AntiAliasing)); err != nil {
			return err
		}
		c.appliedAA = p.AntiAliasing
	}
	if err := r.SetPreset(p.Preset); err != nil {
		return err
	}
	v, old := p.Video, c.appliedVideo
	if c.videoRenderer == r && v == old {
		return nil
	}
	if s, ok := any(r).(scaleControl); ok && c.scaleFlag == 0 {
		if err := s.SetResolutionScale(v.ResolutionScale); err != nil {
			return err
		}
	}
	if e, ok := any(r).(effectControl); ok {
		if err := e.SetEffects(v.Shadows, v.SSAO, v.Bloom); err != nil {
			return err
		}
	}
	if e, ok := any(r).(exposureControl); ok {
		if err := e.SetExposure(v.Brightness); err != nil {
			return err
		}
	}
	if err := r.SetGraphicsFeatures(v.HardwareRayQueries, v.GeometryStreaming, v.VirtualTextures); err != nil {
		return err
	}
	c.appliedVideo, c.videoRenderer = v, r
	return nil
}

// applyDisplay changes the window. Only differences are sent: a window
// manager may have left fullscreen on its own since.
func (c *client) applyDisplay() {
	v, old, first := c.prefs.Video, c.shownVideo, !c.displayApplied
	c.shownVideo, c.displayApplied = v, true
	if m, ok := any(c.window).(monitorControl); ok {
		if c.menu.Monitors = m.MonitorNames(); first || v.Monitor != old.Monitor {
			if err := m.SetFullscreenMonitor(v.Monitor); err != nil {
				c.warn("monitor unavailable", err)
			}
		}
	}
	if h, ok := c.window.Host().(fullscreenHost); ok && (first && v.Fullscreen || !first && v.Fullscreen != old.Fullscreen) && h.IsFullscreen() != v.Fullscreen {
		if m, ok := any(c.window).(monitorControl); !ok {
			h.SetFullscreen(v.Fullscreen)
		} else if err := m.SetFullscreen(v.Fullscreen); err != nil {
			c.warn("monitor unavailable", err)
		}
	}
	if s, ok := any(c.window).(vsyncControl); ok && c.shownVSync != c.prefs.VSync {
		if err := s.SetVSync(c.prefs.VSync); err != nil {
			c.warn("vsync unavailable", err)
		}
	}
	c.shownVSync = c.prefs.VSync
	if l, ok := any(c.window).(capControl); ok {
		limit := frameCap(v, c.menu.Screen(), c.onBattery)
		if first || limit != c.shownCap {
			l.SetMaxFPS(limit)
			c.shownCap = limit
		}
	}
}

// frameCap returns the frames a second to draw at most, 0 for no limit: the
// player's cap, the battery's when that is lower, and menuCap in menus.
func frameCap(v settings.Video, screen menu.Screen, onBattery bool) int {
	limit := v.FrameCap
	lower := func(n int) {
		if n != 0 && (limit == 0 || n < limit) {
			limit = n
		}
	}
	if onBattery {
		lower(v.BatteryCap)
	}
	if screen != menu.Play && screen != menu.Dialogue {
		lower(menuCap)
	}
	return limit
}

func (c *client) warn(msg string, err error) {
	if c.saves != nil {
		c.saves.log.Warn(msg, "err", err)
	}
}

// applyOptions follows a settings change outside the picture: language,
// subtitles and bindings. All of them redraw the HUD texts.
func (c *client) applyOptions(m *core.ActionMap, in *core.InputSnapshot, rebound bool) error {
	var old settings.Preferences
	old, c.shown = c.shown, c.prefs
	if rebound {
		if err := input.Apply(m, c.prefs.Bindings, in); err != nil {
			return err
		}
	}
	if old.Language != c.prefs.Language {
		files, language := c.dev.catalogue(loc.Files, c.prefs.Language)
		cat, err := text.Load(files, language, c.dev.pseudo(), nil)
		if err != nil {
			return fmt.Errorf("language %s: %w", language, err)
		}
		c.locale, c.retitle = cat, true
	}
	if rebound || old.Language != c.prefs.Language || old.SubtitleSize != c.prefs.SubtitleSize || old.SubtitleBackground != c.prefs.SubtitleBackground {
		c.relabel = true
	}
	return nil
}

// redrawTexts brings the window title and the HUD texts up to date. It
// runs in Update: drawing text is no work for the fixed tick that found
// the change.
func (c *client) redrawTexts() {
	if c.retitle {
		c.window.SetTitle(c.locale.Format("game.title", 0, nil))
	}
	if c.relabel {
		win, _ := c.app.Resource[platform.Window]()
		c.loadHUD(c.app.MustResource[*core.ActionMap](), win)
	}
	c.retitle, c.relabel = false, false
}
