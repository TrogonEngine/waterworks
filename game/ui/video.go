package ui

import (
	"strconv"

	"github.com/trogonengine/trogon/core/contracts/ui"
	"github.com/trogonengine/waterworks/game/settings"
)

// trialTicks is how long a video change lasts unless the player keeps it,
// so a picture that cannot be read comes back on its own (§15.19).
const trialTicks = 15 * 60

// videoState is what the video pages can change.
type videoState struct {
	settings.Video
	preset, aa string
	scale      float32
	vsync      bool
}

func videoOf(p *settings.Preferences) videoState {
	return videoState{p.Video, p.Preset, p.AntiAliasing, p.UIScale, p.VSync}
}

func (v videoState) restore(p *settings.Preferences) {
	p.Video, p.Preset, p.AntiAliasing, p.UIScale, p.VSync = v.Video, v.preset, v.aa, v.scale, v.vsync
}

// Unconfirmed reports a video change still on trial. The host must not
// write it to the settings file.
func (m *Menu) Unconfirmed() bool { return m.trial }

// Discard undoes a video change on trial, for a host that is quitting.
func (m *Menu) Discard(p *settings.Preferences) {
	if m.trial {
		m.trial = false
		m.before.restore(p)
	}
}

func (m *Menu) secondsLeft() int {
	if !m.trial || m.expires <= m.now {
		return 0
	}
	return int((m.expires - m.now + 59) / 60)
}

func (m *Menu) revert(p *settings.Preferences) Result {
	m.Discard(p)
	if m.screen == Confirm && m.question == confirmVideo {
		m.show(m.from, m.fromRow, p)
	}
	return Result{Changed: true}
}

func (m *Menu) videoList(l *list, p *settings.Preferences) {
	choice := func(key, text, value string) {
		l.add(row{key: key, text: text, kind: ui.Button, arg: "value", argValue: value})
	}
	// need disables the row just added when the engine cannot apply it.
	need := func(has bool) { l.rows[l.count-1].disabled = !has }
	if m.screen == Video {
		l.title = "settings.video"
		for _, preset := range [...]string{"Low", "Default", "High"} {
			l.toggle("video."+preset, p.Preset == preset)
		}
		l.button("video.aa." + p.AntiAliasing)
		if p.ResolutionScale == 0 {
			l.button("video.resolution.auto")
		} else {
			choice("video.resolution", "video.resolution.value", strconv.Itoa(int(p.ResolutionScale*100)))
		}
		need(m.Has.Resolution)
		l.toggle("video.shadows", p.Shadows)
		need(m.Has.Effects)
		l.toggle("video.ssao", p.SSAO)
		need(m.Has.Effects)
		l.toggle("video.bloom", p.Bloom)
		need(m.Has.Effects)
	} else if m.screen == Graphics {
		l.title = "settings.graphics"
		l.toggle("video.hardware", p.HardwareRayQueries)
		if p.Preset == "Low" || !p.Shadows || !p.SSAO {
			need(false)
			l.subtitle = "video.rays.requires"
		} else if p.HardwareRayQueries {
			l.subtitle = "video.rays.fallback"
		}
		l.toggle("video.geometry", p.GeometryStreaming)
		l.toggle("video.virtual", p.VirtualTextures)
	} else {
		l.title = "settings.display"
		l.toggle("display.fullscreen", p.Fullscreen)
		need(m.Has.Fullscreen)
		monitor := row{key: "display.monitor", text: "display.monitor.auto", kind: ui.Button, arg: "value", argValue: p.Monitor, disabled: len(m.Monitors) < 2}
		if p.Monitor != "" {
			monitor.text = "display.monitor.value"
		}
		l.add(monitor)
		l.toggle("display.vsync", p.VSync)
		need(m.Has.VSync)
		for _, c := range [...]struct {
			key string
			cap int
		}{{"display.cap", p.FrameCap}, {"display.battery", p.BatteryCap}} {
			if c.cap == 0 {
				l.add(row{key: c.key, text: c.key + ".off", kind: ui.Button})
			} else {
				choice(c.key, c.key+".value", strconv.Itoa(c.cap))
			}
			need(m.Has.FrameCap)
		}
		choice("display.brightness", "", brightness(p.Brightness))
		need(m.Has.Brightness)
		l.slider("video.scale", p.UIScale)
	}
	keep := row{key: "video.keep", kind: ui.Button, disabled: !m.trial}
	if m.trial {
		keep.text = "video.keep.left"
	}
	l.add(keep)
	l.button("settings.back")
}

// brightness shows steps of a quarter EV as a whole number with its sign.
func brightness(ev float32) string {
	n := strconv.Itoa(int(ev * 4))
	if ev > 0 {
		n = "+" + n
	}
	return n
}

// video changes one picture setting at once and starts its trial.
func (m *Menu) video(key string, delta int, activate bool, p *settings.Preferences) (Result, bool) {
	old := videoOf(p)
	toggle := func(v *bool) {
		if activate {
			*v = !*v
		}
	}
	caps := settings.FrameCaps()
	scales := settings.ResolutionScales()
	switch key {
	case "settings.back":
		return Result{}, false
	case "video.keep":
		if !activate || !m.trial {
			return Result{}, true
		}
		m.trial = false
		m.focus++ // the row is now disabled
		return Result{Changed: true}, true
	case "video.Low", "video.Default", "video.High":
		if activate {
			p.Preset = key[len("video."):]
		}
	case "video.aa." + p.AntiAliasing:
		modes := []string{"auto", "off", "fxaa", "msaa4x"}
		if m.NoMSAA {
			modes = modes[:3]
		}
		p.AntiAliasing = cycle(modes, p.AntiAliasing, delta)
	case "video.resolution", "video.resolution.auto":
		p.ResolutionScale = cycle(scales[:], p.ResolutionScale, delta)
	case "video.shadows":
		toggle(&p.Shadows)
	case "video.ssao":
		toggle(&p.SSAO)
	case "video.bloom":
		toggle(&p.Bloom)
	case "video.hardware":
		toggle(&p.HardwareRayQueries)
	case "video.geometry":
		toggle(&p.GeometryStreaming)
	case "video.virtual":
		toggle(&p.VirtualTextures)
	case "video.scale":
		if activate {
			p.UIScale = cycle([]float32{1, 1.25, 1.5}, p.UIScale, 1)
		} else {
			p.UIScale = min(1.5, max(1, p.UIScale+.25*float32(delta)))
		}
	case "display.fullscreen":
		toggle(&p.Fullscreen)
	case "display.monitor":
		p.Monitor = cycle(append([]string{""}, m.Monitors...), p.Monitor, delta)
	case "display.vsync":
		toggle(&p.VSync)
	case "display.cap":
		p.FrameCap = cycle(caps[:], p.FrameCap, delta)
	case "display.battery":
		p.BatteryCap = cycle(caps[:], p.BatteryCap, delta)
	case "display.brightness":
		if delta == 0 {
			p.Brightness = 0 // Enter resets
		} else {
			p.Brightness = step(p.Brightness+1, delta, .25, 0, 2) - 1
		}
	}
	if videoOf(p) == old {
		return Result{}, true
	}
	if !m.trial {
		m.trial, m.before = true, old
	}
	m.expires = m.now + trialTicks
	if videoOf(p) == m.before {
		m.trial = false // back where it started
	}
	return Result{Changed: true}, true
}
