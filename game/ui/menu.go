// Package ui holds the game menu state and navigation shared by window
// and headless hosts. It uses action names, never physical key codes.
package ui

import (
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/ui"
	"github.com/trogonengine/waterworks/game/input"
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
	Display
	Controls
	Keys
	Pads
	Rebind
	Language
	Access
	Credits
	Confirm
	Notice
	Graphics
)

// SaveState tells the main menu what Continue can do.
type SaveState uint8

const (
	NoSave SaveState = iota
	GoodSave
	// DamagedSave means files exist but neither generation loads.
	DamagedSave
	// NewerSave was written by a newer build, and is left alone.
	NewerSave
)

// Available names the settings the engine can change while the game runs.
// The rows of the others are disabled.
type Available struct {
	Effects, Resolution, Brightness bool
	Fullscreen, VSync, FrameCap     bool
}

// Menu is the state of every modal screen. The host fills the exported
// fields. The zero value is the main menu of a game without saves.
type Menu struct {
	// Software devices cannot attach multisampled depth.
	NoMSAA bool
	Has    Available
	Saved  SaveState
	// Monitors names the connected monitors. With fewer than two there is
	// nothing to choose.
	Monitors []string
	// Label names a physical button in the player's layout.
	Label func(input.Button) string
	// Licences are the lines of the credits.
	Licences []string

	screen, back  Screen
	saved         bool // since the pause menu opened
	swallow       bool // a direction key that was just bound is still down
	line          session.TenderLine
	focus         int
	page, offset  int
	repeatCredits uint64
	scroll        float32
	held          core.Action
	repeat        uint64

	question confirmation
	from     Screen
	fromRow  string
	notice   notice
	notices  []notice

	action   int // being rebound
	other    int // has the button already
	pads     bool
	reserved bool
	taken    input.Button

	trial   bool
	before  videoState
	expires uint64
	now     uint64
}

type notice struct{ key, value string }

type Result struct {
	Start, Quit, Changed bool
	// Continue loads the newest save, Save writes one, and ToMain saves
	// and returns to the main menu. Discard quits without saving.
	Continue, Save, ToMain, Discard bool
	// Rebound reports new bindings, to be compiled this tick.
	Rebound bool
	Command session.Command
	Value   float32
	// Preview is local feedback. Listening at the current level does not
	// issue a simulation command or dirty the settings file.
	Preview     bool
	PreviewGain float32
}

type Translator interface {
	Format(string, int, map[string]string) string
}

func (m *Menu) ShowLoadError() { m.open(LoadError) }

// ShowMain returns to the main menu, after the host has saved.
// Continue is focused when there is a save.
func (m *Menu) ShowMain() {
	m.open(Main)
	if m.Saved == GoodSave {
		m.focus = 1
	}
}

// ShowPlay enters the game, after the host has loaded a save.
func (m *Menu) ShowPlay() { m.open(Play) }

// Return opens a screen that another program of the game was at, after the
// host has loaded its state. One that belongs to more than that, such as a
// question, becomes the pause or the main menu.
func (m *Menu) Return(screen Screen, playing bool) {
	m.back, m.from = Main, Main
	if playing {
		m.back, m.from = Paused, Paused
	}
	switch screen {
	case Main, Paused, Audio, Settings, Video, Display, Controls, Keys, Pads, Language, Access, Credits:
		m.open(screen)
	default:
		m.open(m.back)
	}
}

// DropNotices forgets the notices that are not open yet.
func (m *Menu) DropNotices() { m.notices = nil }

// Warn queues a one-button notice. It opens over the main menu or over
// play, which it pauses.
// value fills {value} in its text.
func (m *Menu) Warn(key, value string) { m.notices = append(m.notices, notice{key, value}) }

func (m *Menu) Screen() Screen { return m.screen }
func (m *Menu) open(screen Screen) {
	m.screen = screen
	m.saved = false
	m.scroll = 0
	m.focus = 0
	m.held = 0
}

// row is one line of a list screen. Text defaults to the key.
type row struct {
	key, text string
	kind      ui.Kind
	value     float32
	disabled  bool
	// arg and argValue fill one placeholder. Values that need a
	// translation use argKey instead.
	arg, argValue, argKey string
}

type list struct {
	title, subtitle string
	rows            [12]row
	count           int
}

func (l *list) add(r row) {
	l.rows[l.count] = r
	l.count++
}
func (l *list) button(keys ...string) {
	for _, key := range keys {
		l.add(row{key: key, kind: ui.Button})
	}
}
func (l *list) slider(key string, v float32) { l.add(row{key: key, kind: ui.Slider, value: v}) }
func (l *list) toggle(key string, on bool) {
	r := row{key: key, kind: ui.Toggle}
	if on {
		r.value = 1
	}
	l.add(r)
}
func (l *list) find(key string) int {
	for i := range l.count {
		if l.rows[i].key == key {
			return i
		}
	}
	return 0
}

// list describes every screen except the book, dialogue and credits,
// which have layouts of their own.
func (m *Menu) list(p *settings.Preferences) list {
	var l list
	switch m.screen {
	case LoadError:
		l.title = "load.failed"
		l.button("load.retry", "load.main")
	case Main:
		l.title = "game.title"
		l.button("menu.new")
		next := row{key: "menu.continue", kind: ui.Button, disabled: m.Saved != GoodSave}
		switch m.Saved {
		case DamagedSave:
			next.text = "menu.damaged"
		case NewerSave:
			next.text = "menu.newer"
		}
		l.add(next)
		l.button("menu.settings", "menu.credits", "menu.quit")
	case Paused:
		l.title = "pause.title"
		l.button("pause.resume")
		save := row{key: "pause.save", kind: ui.Button}
		if m.saved {
			save.text = "pause.saved"
		}
		l.add(save)
		l.button("menu.settings", "pause.exit", "menu.quit")
	case Settings:
		l.title = "menu.settings"
		l.button("settings.audio", "settings.video", "settings.display", "settings.controls", "settings.language", "settings.access", "settings.graphics", "settings.back")
	case Audio:
		l.title = "settings.audio"
		l.slider("audio.master", p.Master)
		l.slider("audio.music", p.Music)
		l.slider("audio.sfx", p.SFX)
		l.slider("audio.ui", p.UI)
		l.slider("audio.voice", p.Voice)
		l.toggle("audio.mute", p.MuteUnfocused)
		l.button("settings.back")
	case Video, Display, Graphics:
		m.videoList(&l, p)
	case Controls:
		l.title = "settings.controls"
		l.button("controls.keys", "controls.pads")
		l.slider("controls.sensitivity", p.Sensitivity)
		l.toggle("controls.invert", p.InvertY)
		l.slider("controls.deadzone", p.StickDeadzone)
		l.button("settings.back")
	case Keys, Pads:
		m.bindingList(&l, p)
	case Rebind:
		l.title = "rebind.title"
		l.subtitle = "rebind.key"
		if m.pads {
			l.subtitle = "rebind.pad"
		}
		if m.reserved {
			l.subtitle = "rebind.reserved"
		}
		l.add(row{key: "rebind.cancel", kind: ui.Label, disabled: true})
	case Language:
		l.title = "settings.language"
		for _, locale := range settings.Languages() {
			l.toggle("language."+locale, p.Language == locale)
		}
		l.button("settings.back")
	case Access:
		l.title = "settings.access"
		l.add(row{key: "access.size", text: "access.size." + percent(p.SubtitleSize), kind: ui.Button})
		l.toggle("access.background", p.SubtitleBackground)
		l.toggle("access.captions", p.Captions)
		l.toggle("access.motion", p.ReducedMotion)
		l.toggle("access.run", p.ToggleRun)
		l.toggle("access.hold", p.ToggleInteract)
		l.button("settings.back")
	case Confirm:
		m.confirmList(&l)
	case Notice:
		l.title, l.subtitle = "notice."+m.notice.key, "notice."+m.notice.key+".text"
		l.button("notice.ok")
	}
	return l
}

func percent(v float32) string {
	switch v {
	case 1.5:
		return "150"
	case 2:
		return "200"
	}
	return "100"
}

// title returns the arguments of the few titles that take one.
func (m *Menu) titleArgs(c Translator) map[string]string {
	switch {
	case m.screen == Notice:
		return map[string]string{"value": m.notice.value}
	case m.screen == Rebind:
		return map[string]string{"action": m.actionName(c, m.action)}
	case m.screen == Confirm && m.question == confirmSwap:
		return map[string]string{"key": m.label(m.taken), "action": m.actionName(c, m.other)}
	}
	return nil
}

func (m *Menu) Panel(c Translator, p settings.Preferences) ui.Panel {
	switch m.screen {
	case Play:
		return ui.Panel{Focus: m.focus}
	case Dialogue:
		return m.dialoguePanel(c)
	case Book:
		return m.bookPanel(c)
	case Credits:
		return m.creditsPanel(c)
	}
	l := m.list(&p)
	args := m.titleArgs(c)
	panel := ui.Panel{Focus: m.focus, Title: c.Format(l.title, 0, args)}
	if l.subtitle != "" {
		panel.Subtitle = c.Format(l.subtitle, m.secondsLeft(), args)
	}
	for _, r := range l.rows[:l.count] {
		if r.text == "" {
			r.text = r.key
		}
		var args map[string]string
		if r.argKey != "" {
			r.argValue = c.Format(r.argKey, 0, nil)
		}
		if r.arg != "" {
			args = map[string]string{r.arg: r.argValue}
		}
		panel.Add(ui.Item{Key: r.key, Kind: r.kind, Value: r.value, Disabled: r.disabled, Text: c.Format(r.text, m.secondsLeft(), args)})
	}
	return panel
}

// parent returns the screen Back leads to and the row to focus there.
func (m *Menu) parent() (Screen, string) {
	switch m.screen {
	case Audio:
		return Settings, "settings.audio"
	case Video:
		return Settings, "settings.video"
	case Graphics:
		return Settings, "settings.graphics"
	case Display:
		return Settings, "settings.display"
	case Controls:
		return Settings, "settings.controls"
	case Language:
		return Settings, "settings.language"
	case Access:
		return Settings, "settings.access"
	case Keys:
		return Controls, "controls.keys"
	case Pads:
		return Controls, "controls.pads"
	case Settings:
		return m.back, "menu.settings"
	case Credits:
		return Main, "menu.credits"
	case Confirm:
		return m.from, m.fromRow
	}
	return m.screen, ""
}

// show opens a screen with the row for key focused.
func (m *Menu) show(screen Screen, key string, p *settings.Preferences) {
	m.open(screen)
	l := m.list(p)
	m.focus = l.find(key)
	if l.rows[m.focus].disabled {
		m.move(&l, 1)
	}
}

func (m *Menu) leave(p *settings.Preferences) Result {
	if m.trial && (m.screen == Video || m.screen == Display || m.screen == Graphics) {
		m.ask(confirmVideo, p)
		return Result{}
	}
	if m.screen == Confirm && m.question == confirmVideo {
		return m.revert(p)
	}
	screen, key := m.parent()
	m.show(screen, key, p)
	return Result{}
}

// Tick runs at 60 Hz. Click is a hit-tested row, or -1. Pointer hover
// alone never overrides the keyboard selection.
func (m *Menu) Tick(a core.ActionSnapshot, bindings *core.ActionMap, p *settings.Preferences, focusLost bool, click int) Result {
	m.now = a.Tick
	pressed := func(name string) bool { return a.Pressed&bindings.Action(name) != 0 }
	if m.trial && m.now >= m.expires {
		return m.revert(p)
	}
	if len(m.notices) > 0 && (m.screen == Main || m.screen == Play) {
		m.from, m.notice, m.notices = m.screen, m.notices[0], m.notices[1:]
		m.open(Notice)
		if m.from == Play {
			return Result{Command: session.Pause}
		}
		return Result{}
	}
	switch m.screen {
	case Play:
		if pressed("pause") || (focusLost && p.PauseUnfocused) {
			m.open(Paused)
			return Result{Command: session.Pause}
		}
		return Result{}
	case Dialogue:
		if !focusLost && (pressed("activate") || pressed("resume") || pressed("menu.click") && click == m.focus) {
			m.open(Play)
			return Result{Command: session.Resume}
		}
		return Result{}
	case Rebind:
		return Result{} // Capture has the buttons
	case Notice:
		if pressed("activate") || pressed("resume") || pressed("menu.click") && click == 0 {
			if m.from == Play {
				m.ShowPlay()
				return Result{Command: session.Resume}
			}
			m.ShowMain()
		}
		return Result{}
	}
	if pressed("resume") {
		switch m.screen {
		case Main, LoadError:
		case Book, Paused:
			m.open(Play)
			return Result{Command: session.Resume}
		default:
			return m.leave(p)
		}
		return Result{}
	}
	var next core.Action
	for _, name := range [...]string{"menu.up", "menu.down", "menu.left", "menu.right"} {
		action := bindings.Action(name)
		if (a.Down|a.Pressed)&action != 0 {
			next = action
			break
		}
	}
	if m.swallow {
		m.swallow = next != 0 && a.Pressed&next == 0
		if m.swallow {
			next = 0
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
	if !fire {
		next = 0
	}
	if m.screen == Book {
		if focusLost {
			m.scroll = 0
			m.held = 0
			return Result{}
		}
		if !pressed("menu.click") {
			click = -1
		}
		return m.read(next, bindings, click, pressed("activate"))
	}
	if m.screen == Credits {
		if pressed("activate") || pressed("menu.click") && click == creditLines {
			return m.leave(p)
		}
		m.scrollCredits(next == bindings.Action("menu.up") && next != 0, next == bindings.Action("menu.down") && next != 0, a.Tick)
		return Result{}
	}
	l := m.list(p)
	// A row can become disabled under the focus.
	if l.rows[m.focus].disabled {
		m.move(&l, 1)
	}
	delta := 0
	if next != 0 {
		switch next {
		case bindings.Action("menu.up"):
			m.move(&l, -1)
		case bindings.Action("menu.down"):
			m.move(&l, 1)
		case bindings.Action("menu.left"):
			delta = -1
		case bindings.Action("menu.right"):
			delta = 1
		}
	}
	activate := pressed("activate")
	if pressed("menu.click") && click >= 0 && click < l.count && !l.rows[click].disabled {
		m.focus = click
		activate = true
	}
	if !activate && delta == 0 {
		return Result{}
	}
	return m.act(l.rows[m.focus], delta, activate, p)
}

func (m *Menu) move(l *list, step int) {
	for range l.count {
		m.focus = (m.focus + l.count + step) % l.count
		if !l.rows[m.focus].disabled {
			return
		}
	}
}

// act applies a row. Left and right give a delta, Enter, A or a click
// activates.
func (m *Menu) act(r row, delta int, activate bool, p *settings.Preferences) Result {
	switch m.screen {
	case Audio:
		if res, ok := m.volume(r.key, delta, p); ok {
			return res
		}
	case Video, Display, Graphics:
		if res, ok := m.video(r.key, delta, activate, p); ok {
			return res
		}
	case Controls:
		if delta == 0 {
			break
		}
		old := *p
		switch r.key {
		case "controls.sensitivity":
			p.Sensitivity = step(p.Sensitivity, delta, .1, .1, 3)
		case "controls.deadzone":
			p.StickDeadzone = step(p.StickDeadzone, delta, .04, .04, .48)
		}
		return Result{Changed: *p != old}
	case Access:
		if r.key == "access.size" {
			sizes := settings.SubtitleSizes()
			p.SubtitleSize = cycle(sizes[:], p.SubtitleSize, delta)
			return Result{Changed: true}
		}
	}
	if !activate {
		return Result{}
	}
	if flag := m.flag(r.key, p); flag != nil {
		*flag = !*flag
		return Result{Changed: true}
	}
	switch r.key {
	case "settings.back":
		return m.leave(p)
	case "menu.new":
		if m.Saved == GoodSave {
			m.ask(confirmNew, p)
			return Result{}
		}
		m.open(Play)
		return Result{Start: true}
	case "menu.continue":
		return Result{Continue: true}
	case "menu.settings":
		m.back = m.screen
		m.open(Settings)
	case "menu.credits":
		m.open(Credits)
		m.offset, m.repeatCredits = 0, m.now+creditPause
	case "menu.quit":
		if m.screen == Main {
			return Result{Quit: true}
		}
		m.ask(confirmQuit, p)
	case "pause.resume":
		m.open(Play)
		return Result{Command: session.Resume}
	case "pause.save":
		m.saved = true
		return Result{Save: true}
	case "pause.exit":
		return Result{ToMain: true}
	case "load.retry":
		m.open(Play)
		return Result{Command: session.RetrySluice}
	case "load.main":
		m.open(Main)
		return Result{Command: session.ResetLevel}
	case "settings.audio":
		m.open(Audio)
	case "settings.video":
		m.show(Video, "video."+p.Preset, p)
	case "settings.graphics":
		m.show(Graphics, "", p)
	case "settings.display":
		m.show(Display, "", p)
	case "settings.controls":
		m.open(Controls)
	case "settings.access":
		m.open(Access)
	case "settings.language":
		m.show(Language, "language."+p.Language, p)
	case "controls.keys":
		m.open(Keys)
	case "controls.pads":
		m.open(Pads)
	default:
		switch m.screen {
		case Language:
			for _, locale := range settings.Languages() {
				if r.key == "language."+locale {
					changed := p.Language != locale
					p.Language = locale
					return Result{Changed: changed}
				}
			}
		case Keys, Pads:
			return m.bind(r.key, p)
		case Confirm:
			return m.answer(r.key, p)
		}
	}
	return Result{}
}

// flag returns the on-off setting behind a row.
func (m *Menu) flag(key string, p *settings.Preferences) *bool {
	switch key {
	case "audio.mute":
		return &p.MuteUnfocused
	case "controls.invert":
		return &p.InvertY
	case "access.background":
		return &p.SubtitleBackground
	case "access.captions":
		return &p.Captions
	case "access.motion":
		return &p.ReducedMotion
	case "access.run":
		return &p.ToggleRun
	case "access.hold":
		return &p.ToggleInteract
	}
	return nil
}

// step moves a slider to the next multiple of size.
func step(v float32, delta int, size, low, high float32) float32 {
	n := int(v/size+.5) + delta
	return min(high, max(low, float32(n)*size))
}

// cycle returns the next value, wrapping. Enter counts as a step right.
func cycle[T comparable](values []T, v T, delta int) T {
	if delta == 0 {
		delta = 1
	}
	for i := range values {
		if values[i] == v {
			return values[(i+len(values)+delta)%len(values)]
		}
	}
	return values[0]
}

func (m *Menu) volume(key string, delta int, p *settings.Preferences) (Result, bool) {
	var command session.Command
	var value *float32
	switch key {
	case "audio.master":
		command, value = session.Master, &p.Master
	case "audio.music":
		command, value = session.Music, &p.Music
	case "audio.sfx":
		command, value = session.SFX, &p.SFX
	case "audio.ui":
		command, value = session.UI, &p.UI
	case "audio.voice":
		command, value = session.Voice, &p.Voice
	default:
		return Result{}, false
	}
	level := min(max(*value+float32(delta)*.05, 0), 1)
	r := Result{Preview: true, PreviewGain: level}
	if command != session.Master {
		r.PreviewGain *= p.Master
	}
	if level != *value {
		*value = level
		r.Changed, r.Command, r.Value = true, command, level
	}
	return r, true
}
