// Package ui holds the game menu state and navigation shared by window
// and headless hosts. It uses action names, never physical key codes.
package ui

import (
	"github.com/trogonengine/core"
	"github.com/trogonengine/core/contracts/ui"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
)

type Screen uint8

const (
	Main Screen = iota
	Play
	Paused
	Audio
	Book
	LoadError
	Settings
	Video
	Dialogue
)

type videoOption struct{ name, key string }

func videoPresets() [3]videoOption {
	return [...]videoOption{
		{"Low", "video.Low"}, {"Default", "video.Default"}, {"High", "video.High"},
	}
}

type Menu struct {
	// Software devices cannot attach multisampled depth.
	NoMSAA       bool
	CanContinue  bool
	screen, back Screen
	line         session.TenderLine
	focus        int
	page, offset int
	scroll       float32
	held         core.Action
	repeat       uint64
}

type Result struct {
	Start, Continue, Quit, Changed bool
	Command                        session.Command
	Value                          float32
	// Preview is local feedback. Listening at the current level does not
	// issue a simulation command or dirty the settings file.
	Preview     bool
	PreviewGain float32
}

type Translator interface {
	Format(string, int, map[string]string) string
}

func (m *Menu) ShowLoadError() { m.open(LoadError) }

func (m *Menu) Screen() Screen { return m.screen }
func (m *Menu) open(screen Screen) {
	m.screen = screen
	m.scroll = 0
	m.focus = 0
	m.held = 0
}

func (m *Menu) Panel(c Translator, p settings.Preferences) ui.Panel {
	panel := ui.Panel{Focus: m.focus}
	add := func(key string, kind ui.Kind, value float32) {
		panel.Add(ui.Item{Key: key, Kind: kind, Value: value, Text: c.Format(key, 0, nil)})
	}
	switch m.screen {
	case LoadError:
		panel.Title = c.Format("load.failed", 0, nil)
		add("load.retry", ui.Button, 0)
		add("load.main", ui.Button, 0)
	case Dialogue:
		return m.dialoguePanel(c)
	case Book:
		return m.bookPanel(c)
	case Main:
		panel.Title = c.Format("game.title", 0, nil)
		if m.CanContinue {
			add("menu.continue", ui.Button, 0)
		}
		add("menu.new", ui.Button, 0)
		add("menu.settings", ui.Button, 0)
		add("menu.quit", ui.Button, 0)
	case Paused:
		panel.Title = c.Format("pause.title", 0, nil)
		add("pause.resume", ui.Button, 0)
		add("menu.settings", ui.Button, 0)
		add("menu.quit", ui.Button, 0)
	case Settings:
		panel.Title = c.Format("menu.settings", 0, nil)
		add("settings.audio", ui.Button, 0)
		add("settings.video", ui.Button, 0)
		add("settings.back", ui.Button, 0)
	case Video:
		panel.Title = c.Format("settings.video", 0, nil)
		for _, preset := range videoPresets() {
			var selected float32
			if p.Preset == preset.name {
				selected = 1
			}
			add(preset.key, ui.Toggle, selected)
		}
		add("video.scale", ui.Slider, p.UIScale)
		add("video.aa."+p.AntiAliasing, ui.Button, 0)
		add("settings.back", ui.Button, 0)
	case Audio:
		panel.Title = c.Format("settings.audio", 0, nil)
		add("audio.master", ui.Slider, p.Master)
		add("audio.music", ui.Slider, p.Music)
		add("audio.sfx", ui.Slider, p.SFX)
		add("audio.ui", ui.Slider, p.UI)
		add("audio.voice", ui.Slider, p.Voice)
		var mute float32
		if p.MuteUnfocused {
			mute = 1
		}
		add("audio.mute", ui.Toggle, mute)
		add("settings.back", ui.Button, 0)
	}
	return panel
}

func (m *Menu) backToSettingsRow() {
	m.open(m.back)
	m.focus = 1
	if m.back == Main && m.CanContinue {
		m.focus++
	}
}

// Tick runs at 60 Hz. Click is a hit-tested row, or -1. Pointer hover
// alone never overrides the keyboard selection.
func (m *Menu) Tick(a core.ActionSnapshot, bindings *core.ActionMap, p *settings.Preferences, focusLost bool, click int) Result {
	pressed := func(name string) bool { return a.Pressed&bindings.Action(name) != 0 }
	if m.screen == Play {
		if pressed("pause") || (focusLost && p.PauseUnfocused) {
			m.open(Paused)
			return Result{Command: session.Pause}
		}
		return Result{}
	}
	if m.screen == Dialogue {
		if !focusLost && (pressed("activate") || pressed("resume") || pressed("menu.click") && click == m.focus) {
			m.open(Play)
			return Result{Command: session.Resume}
		}
		return Result{}
	}
	if pressed("resume") {
		switch m.screen {
		case Audio, Video:
			video := m.screen == Video
			m.open(Settings)
			if video {
				m.focus = 1
			}
		case Settings:
			m.backToSettingsRow()
		case Book, Paused:
			m.open(Play)
			return Result{Command: session.Resume}
		}
		return Result{}
	}
	count := 3
	if m.screen == Main && m.CanContinue {
		count++
	}
	if m.screen == Video {
		count = len(videoPresets()) + 3
	}
	if m.screen == LoadError {
		count = 2
	}
	if m.screen == Audio {
		count = 7
	}
	var next core.Action
	for _, name := range [...]string{"menu.up", "menu.down", "menu.left", "menu.right"} {
		action := bindings.Action(name)
		if (a.Down|a.Pressed)&action != 0 {
			next = action
			break
		}
	}
	fire := next != 0 && (next != m.held || a.Pressed&next != 0)
	m.held = next
	if fire {
		m.repeat = a.Tick*1000 + 400*60
	} else if next != 0 && a.Tick*1000 >= m.repeat {
		fire = true
		// Seven repeats plus the initial change during a one-second hold.
		m.repeat += 90 * 60
	}
	if m.screen == Book {
		if focusLost {
			m.scroll = 0
			m.held = 0
			return Result{}
		}
		if !fire {
			next = 0
		}
		if !pressed("menu.click") {
			click = -1
		}
		return m.read(next, bindings, click, pressed("activate"))
	}
	delta := 0
	if fire {
		switch next {
		case bindings.Action("menu.up"):
			m.focus = (m.focus + count - 1) % count
		case bindings.Action("menu.down"):
			m.focus = (m.focus + 1) % count
		case bindings.Action("menu.left"):
			delta = -1
		case bindings.Action("menu.right"):
			delta = 1
		}
	}
	activate := pressed("activate")
	if pressed("menu.click") && click >= 0 && click < count {
		m.focus = click
		activate = true
	}
	if m.screen == Settings {
		if activate {
			switch m.focus {
			case 0:
				m.open(Audio)
			case 1:
				m.open(Video)
				for i, option := range videoPresets() {
					if option.name == p.Preset {
						m.focus = i
						break
					}
				}
			case 2:
				m.backToSettingsRow()
			}
		}
		return Result{}
	}
	if m.screen == Video {
		if m.focus == len(videoPresets()) {
			old := p.UIScale
			if activate {
				p.UIScale += .25
				if p.UIScale > 1.5 {
					p.UIScale = 1
				}
			} else if delta != 0 {
				p.UIScale = min(1.5, max(1, p.UIScale+.25*float32(delta)))
			}
			return Result{Changed: p.UIScale != old}
		}
		if m.focus == len(videoPresets())+1 {
			if activate {
				delta = 1
			}
			if delta == 0 {
				return Result{}
			}
			modes := []string{"auto", "off", "fxaa", "msaa4x"}
			if m.NoMSAA {
				modes = modes[:3]
			}
			for i, mode := range modes {
				if mode == p.AntiAliasing {
					p.AntiAliasing = modes[(i+len(modes)+delta)%len(modes)]
					return Result{Changed: true}
				}
			}
			p.AntiAliasing = "auto"
			return Result{Changed: true}
		}
		if activate {
			if m.focus == len(videoPresets())+2 {
				m.open(Settings)
				m.focus = 1
				return Result{}
			}
			preset := videoPresets()[m.focus].name
			changed := preset != p.Preset
			p.Preset = preset
			return Result{Changed: changed}
		}
		return Result{}
	}
	if m.screen == LoadError && activate {
		if m.focus == 0 {
			m.open(Play)
			return Result{Command: session.RetrySluice}
		}
		m.open(Main)
		return Result{Command: session.ResetLevel}
	}
	if m.screen == Audio {
		channels := [...]struct {
			command session.Command
			value   *float32
		}{{session.Master, &p.Master}, {session.Music, &p.Music}, {session.SFX, &p.SFX}, {session.UI, &p.UI}, {session.Voice, &p.Voice}}
		if m.focus < len(channels) && (delta != 0 || activate) {
			ch := channels[m.focus]
			level := min(max(*ch.value+float32(delta)*.05, 0), 1)
			r := Result{Preview: true, PreviewGain: level}
			if ch.command != session.Master {
				r.PreviewGain *= p.Master
			}
			if level != *ch.value {
				*ch.value = level
				r.Changed, r.Command, r.Value = true, ch.command, level
			}
			return r
		}
		if m.focus == 5 && activate {
			p.MuteUnfocused = !p.MuteUnfocused
			return Result{Changed: true}
		}
		if m.focus == 6 && activate {
			m.open(Settings)
		}
		return Result{}
	}
	if activate {
		row := m.focus
		if m.screen == Main && m.CanContinue {
			if row == 0 {
				m.open(Play)
				return Result{Start: true, Continue: true}
			}
			row--
		}
		switch row {
		case 0:
			if m.screen == Main {
				m.open(Play)
				return Result{Start: true}
			}
			m.open(Play)
			return Result{Command: session.Resume}
		case 1:
			m.back = m.screen
			m.open(Settings)
		case 2:
			return Result{Quit: true}
		}
	}
	return Result{}
}
