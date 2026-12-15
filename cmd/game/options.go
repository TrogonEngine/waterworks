package main

import (
	"fmt"

	"github.com/trogonengine/core"
	"github.com/trogonengine/core/contracts/platform"
	"github.com/trogonengine/render"
	"github.com/trogonengine/text"
	"github.com/trogonengine/waterworks/assets/loc"
	"github.com/trogonengine/waterworks/game/input"
	"github.com/trogonengine/waterworks/game/settings"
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
	monitorControl interface {
		MonitorNames() []string
		SetFullscreenMonitor(name string) error
	}
	vsyncControl interface{ SetVSync(bool) error }
	capControl   interface{ SetMaxFPS(int) }
)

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
	if c.appliedAA != p.AntiAliasing {
		if err := r.SetAntiAliasing(render.AntiAliasing(p.AntiAliasing)); err != nil {
			return err
		}
		c.appliedAA = p.AntiAliasing
	}
	if err := r.SetPreset(p.Preset); err != nil {
		return err
	}
	v, old := p.Video, c.appliedVideo
	if c.videoApplied && v == old {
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
	c.appliedVideo, c.videoApplied = v, true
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
		h.SetFullscreen(v.Fullscreen)
	}
	if s, ok := any(c.window).(vsyncControl); ok && c.shownVSync != c.prefs.VSync {
		if err := s.SetVSync(c.prefs.VSync); err != nil {
			c.warn("vsync unavailable", err)
		}
	}
	c.shownVSync = c.prefs.VSync
	if l, ok := any(c.window).(capControl); ok {
		limit := v.FrameCap
		if c.onBattery && v.BatteryCap != 0 && (limit == 0 || v.BatteryCap < limit) {
			limit = v.BatteryCap
		}
		if first || limit != c.shownCap {
			l.SetMaxFPS(limit)
			c.shownCap = limit
		}
	}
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
		c.locale = cat
		c.window.SetTitle(cat.Format("game.title", 0, nil))
	}
	if rebound || old.Language != c.prefs.Language || old.SubtitleSize != c.prefs.SubtitleSize || old.SubtitleBackground != c.prefs.SubtitleBackground {
		win, _ := c.app.Resource[platform.Window]()
		c.loadHUD(m, win)
	}
	return nil
}
