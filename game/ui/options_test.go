package ui_test

import (
	"strings"
	"testing"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/platform"
	viewui "github.com/trogonengine/trogon/core/contracts/ui"
	"github.com/trogonengine/trogon/text"
	"github.com/trogonengine/waterworks/assets/loc"
	"github.com/trogonengine/waterworks/game/input"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
	"github.com/trogonengine/waterworks/game/ui"
)

// screens drives a menu by row key, as a player reading it would.
type screens struct {
	t    *testing.T
	m    ui.Menu
	p    settings.Preferences
	a    *core.ActionMap
	app  *core.App
	tick uint64
	cat  *text.Catalog
}

func newScreens(t *testing.T, lang string) *screens {
	t.Helper()
	s := &screens{t: t, p: settings.Defaults(lang), app: core.NewApp()}
	s.m.Has = ui.Available{Effects: true, Resolution: true, Brightness: true, Fullscreen: true, VSync: true, FrameCap: true}
	s.m.Monitors = []string{"DP-1", "HDMI-A-1"}
	if err := input.Install(s.app); err != nil {
		t.Fatal(err)
	}
	if err := s.app.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.app.Shutdown() })
	s.a = s.app.MustResource[*core.ActionMap]()
	var err error
	if s.cat, err = text.Load(loc.Files, lang, false, nil); err != nil {
		t.Fatal(err)
	}
	return s
}

func (s *screens) press(action string, row int) ui.Result {
	s.tick++
	return s.m.Tick(core.ActionSnapshot{Tick: s.tick, Pressed: s.a.Action(action)}, s.a, &s.p, false, row)
}

func (s *screens) panel() viewui.Panel {
	s.t.Helper()
	p := s.m.Panel(s.cat, s.p)
	var packet viewui.Packet
	if !packet.Pack(p) {
		s.t.Fatalf("screen %d does not fit a packet", s.m.Screen())
	}
	height := 100 + 54*p.Count
	if p.Subtitle != "" {
		height += 30
	}
	if height > 720 {
		s.t.Errorf("screen %d is %d px high", s.m.Screen(), height)
	}
	for _, text := range append([]string{p.Title, p.Subtitle}, texts(p)...) {
		if strings.ContainsAny(text, "{}") || strings.HasPrefix(text, "menu.") || strings.HasPrefix(text, "confirm.") {
			s.t.Errorf("screen %d shows %q", s.m.Screen(), text)
		}
	}
	for _, item := range p.Items[:p.Count] {
		if item.Text == item.Key {
			s.t.Errorf("untranslated %q", item.Key)
		}
	}
	return p
}

func texts(p viewui.Panel) (out []string) {
	for _, item := range p.Items[:p.Count] {
		out = append(out, item.Text)
	}
	return out
}

func (s *screens) click(key string) ui.Result {
	s.t.Helper()
	p := s.panel()
	for i, item := range p.Items[:p.Count] {
		if item.Key == key {
			r := s.press("menu.click", i)
			s.panel()
			return r
		}
	}
	s.t.Fatalf("no row %q on screen %d", key, s.m.Screen())
	return ui.Result{}
}

func (s *screens) at(want ui.Screen, focus string) {
	s.t.Helper()
	p := s.panel()
	if s.m.Screen() != want || p.Action(p.Focus) != focus {
		s.t.Fatalf("on screen %d at %q, want %d at %q", s.m.Screen(), p.Action(p.Focus), want, focus)
	}
}

// input feeds raw events to the rebind prompt.
func (s *screens) input(e core.InputEvent) ui.Result {
	s.t.Helper()
	e.Source = core.SourceAgent
	e.Kind = core.InputPress
	s.app.Input().Push(e)
	if err := (core.ManualDriver{}).Step(s.app); err != nil {
		s.t.Fatal(err)
	}
	r := s.m.Capture(s.app.Input().Snapshot(), &s.p)
	e.Kind = core.InputRelease
	s.app.Input().Push(e)
	if err := (core.ManualDriver{}).Step(s.app); err != nil {
		s.t.Fatal(err)
	}
	return r
}

// Every page opens from the main menu and from pause, and Back returns to
// the row that opened it.
func TestSettingsPagesReturn(t *testing.T) {
	for _, lang := range settings.Languages() {
		s := newScreens(t, lang)
		for _, root := range []ui.Screen{ui.Main, ui.Paused} {
			if root == ui.Paused {
				s.click("menu.new")
				s.press("pause", -1)
			}
			s.click("menu.settings")
			for key, page := range map[string]ui.Screen{
				"settings.audio": ui.Audio, "settings.video": ui.Video, "settings.display": ui.Display,
				"settings.controls": ui.Controls, "settings.language": ui.Language, "settings.access": ui.Access, "settings.graphics": ui.Graphics,
			} {
				s.click(key)
				if s.m.Screen() != page {
					t.Fatal(key, s.m.Screen())
				}
				if page == ui.Controls {
					for key, page := range map[string]ui.Screen{"controls.keys": ui.Keys, "controls.pads": ui.Pads} {
						s.click(key)
						s.at(page, "bind."+map[ui.Screen]string{ui.Keys: "move.forward", ui.Pads: "run"}[page])
						s.press("resume", -1)
						s.at(ui.Controls, key)
					}
				}
				s.click("settings.back")
				s.at(ui.Settings, key)
			}
			s.press("resume", -1)
			s.at(root, "menu.settings")
		}
	}
}

func TestContinueAndNewGame(t *testing.T) {
	s := newScreens(t, "en")
	s.m.ShowMain()
	s.at(ui.Main, "menu.new")
	if r := s.click("menu.continue"); r.Continue {
		t.Fatal("continued without a save")
	}
	for state, text := range map[ui.SaveState]string{ui.DamagedSave: "damaged", ui.NewerSave: "newer version"} {
		s.m.Saved = state
		if p := s.panel(); !p.Items[1].Disabled || !strings.Contains(p.Items[1].Text, text) {
			t.Error(state, p.Items[1])
		}
	}
	s.m.Saved = ui.GoodSave
	s.m.ShowMain()
	s.at(ui.Main, "menu.continue")
	if r := s.press("activate", -1); !r.Continue || s.m.Screen() != ui.Main {
		t.Fatal("continue", r)
	}
	if r := s.click("menu.new"); r.Start {
		t.Fatal("overwrote a save without asking")
	}
	s.at(ui.Confirm, "confirm.cancel") // the safe answer
	s.press("activate", -1)
	s.at(ui.Main, "menu.new")
	s.click("menu.new")
	if r := s.click("confirm.new.yes"); !r.Start || s.m.Screen() != ui.Play {
		t.Fatal("new game", r)
	}
}

func TestPauseSaveAndQuit(t *testing.T) {
	s := newScreens(t, "en")
	s.click("menu.new")
	s.press("pause", -1)
	if r := s.click("pause.save"); !r.Save || s.panel().Items[1].Text != "Saved" {
		t.Fatal("save", r)
	}
	s.press("resume", -1)
	s.press("pause", -1)
	if s.panel().Items[1].Text != "Save" {
		t.Fatal("the next pause still says Saved")
	}
	s.click("menu.quit")
	s.at(ui.Confirm, "confirm.quit.save")
	s.press("resume", -1)
	s.at(ui.Paused, "menu.quit")
	s.click("menu.quit")
	if r := s.click("confirm.quit.discard"); !r.Quit || !r.Discard {
		t.Fatal(r)
	}
	if r := s.click("confirm.quit.save"); !r.Quit || r.Discard {
		t.Fatal(r)
	}
	s.click("confirm.cancel")
	if r := s.click("pause.exit"); !r.ToMain {
		t.Fatal(r)
	}
}

func TestVideoApplyRevertsAfter15s(t *testing.T) {
	open := func(t *testing.T, page, row string) (*screens, settings.Preferences) {
		s := newScreens(t, "en")
		s.click("menu.settings")
		s.click(page)
		before := s.p
		if r := s.click(row); !r.Changed || s.p == before || !s.m.Unconfirmed() {
			t.Fatal(row, "did not apply at once", r)
		}
		return s, before
	}
	idle := func(s *screens, ticks int) (r ui.Result) {
		for range ticks {
			if r = s.press("", -1); r.Changed {
				return r
			}
		}
		return r
	}
	pages := map[string][]string{
		"settings.video":    {"video.Low", "video.aa.auto", "video.resolution.auto", "video.shadows", "video.ssao", "video.bloom"},
		"settings.graphics": {"video.hardware", "video.geometry", "video.virtual"},
		"settings.display":  {"display.fullscreen", "display.monitor", "display.vsync", "display.cap", "display.battery", "video.scale"},
	}
	for page, rows := range pages {
		for _, row := range rows {
			s, before := open(t, page, row)
			if r := idle(s, 15*60-1); r.Changed || s.p == before {
				t.Fatal(row, "reverted early")
			}
			if r := s.press("", -1); !r.Changed || s.p != before || s.m.Unconfirmed() {
				t.Fatal(row, "did not revert after 15 s")
			}
		}
	}
	t.Run("keep", func(t *testing.T) {
		s, before := open(t, "settings.video", "video.Low")
		if got := s.panel().Items[8].Text; got != "Keep changes · 15 s" {
			t.Fatal(got)
		}
		if r := s.click("video.keep"); !r.Changed || s.m.Unconfirmed() {
			t.Fatal(r)
		}
		s.at(ui.Video, "settings.back")
		if idle(s, 20*60); s.p == before {
			t.Fatal("a kept change reverted")
		}
	})
	t.Run("another change restarts the count", func(t *testing.T) {
		s, before := open(t, "settings.video", "video.Low")
		idle(s, 14*60)
		s.click("video.bloom")
		if r := idle(s, 14*60); r.Changed {
			t.Fatal("reverted from the first change")
		}
		if idle(s, 60); s.p != before {
			t.Fatal("did not revert both")
		}
	})
	t.Run("leaving asks", func(t *testing.T) {
		s, before := open(t, "settings.display", "display.vsync")
		s.press("resume", -1)
		s.at(ui.Confirm, "confirm.video.keep")
		if idle(s, 15*60); s.p != before || s.m.Screen() != ui.Display {
			t.Fatal("the question outlived the trial", s.m.Screen())
		}
		s.click("display.vsync")
		s.click("settings.back")
		if s.click("confirm.video.keep"); s.p.VSync || s.m.Unconfirmed() {
			t.Fatal("not kept")
		}
		s.at(ui.Settings, "settings.display")
		s.click("settings.display")
		s.click("display.vsync")
		s.click("settings.back")
		if s.click("confirm.video.revert"); s.p.VSync {
			t.Fatal("not reverted")
		}
		s.at(ui.Display, "settings.back")
	})
	t.Run("back to the old value", func(t *testing.T) {
		s, _ := open(t, "settings.video", "video.bloom")
		if s.click("video.bloom"); s.m.Unconfirmed() {
			t.Fatal("nothing left to confirm")
		}
	})
}

// A switch the engine cannot apply is never offered as working.
func TestUnavailableSettingsDisabled(t *testing.T) {
	s := newScreens(t, "en")
	s.m.Has, s.m.Monitors = ui.Available{}, nil
	s.click("menu.settings")
	s.click("settings.video")
	before := s.p
	for _, row := range []string{"video.resolution.auto", "video.shadows", "video.ssao", "video.bloom", "video.keep"} {
		s.click(row)
	}
	s.click("settings.back")
	s.click("settings.display")
	s.at(ui.Display, "video.scale")
	for _, row := range []string{"display.fullscreen", "display.monitor", "display.vsync", "display.cap", "display.battery", "display.brightness"} {
		s.click(row)
	}
	if s.p != before {
		t.Fatal("a disabled row changed a setting")
	}
}

func TestRebindPrompt(t *testing.T) {
	pad := func(code uint16) core.InputEvent { return core.InputEvent{Device: core.DeviceGamepad, Code: code} }
	k := func(code uint16) core.InputEvent { return core.InputEvent{Code: code} }
	s := newScreens(t, "en")
	s.click("menu.settings")
	s.click("settings.controls")
	s.click("controls.keys")
	s.click("bind.run")
	if got := s.panel().Title; s.m.Screen() != ui.Rebind || got != "Run" {
		t.Fatal(got)
	}
	if r := s.input(pad(3)); r.Changed || s.m.Screen() != ui.Rebind {
		t.Fatal("a pad button answered for the keyboard")
	}
	if r := s.input(k(227)); r.Changed || !strings.Contains(s.panel().Subtitle, "reserved") {
		t.Fatal("no word about a reserved key")
	}
	if r := s.input(k(platform.KeySpace)); !r.Changed || !r.Rebound || s.p.Bindings.Keys[input.ActionRun].Code != platform.KeySpace {
		t.Fatal(r)
	}
	s.at(ui.Keys, "bind.run")
	if got := s.panel().Items[4].Text; got != "Run · Space" {
		t.Fatal(got)
	}
	// Escape leaves the old button.
	s.click("bind.drop")
	if r := s.input(k(platform.KeyEscape)); r.Changed {
		t.Fatal(r)
	}
	s.at(ui.Keys, "bind.drop")
	// A button in use asks first.
	s.click("bind.drop")
	if r := s.input(k(platform.KeyE)); r.Changed {
		t.Fatal("took a button without asking")
	}
	s.at(ui.Confirm, "confirm.swap.yes")
	if p := s.panel(); p.Title != "E is already in use" || p.Subtitle != "It is set to: Interact" {
		t.Fatal(p.Title, p.Subtitle)
	}
	s.click("confirm.cancel")
	s.at(ui.Keys, "bind.drop")
	s.click("bind.drop")
	s.input(k(platform.KeyE))
	if r := s.click("confirm.swap.yes"); !r.Rebound || s.p.Bindings.Keys[input.ActionInteract].Code != platform.KeyQ || s.p.Bindings.Keys[input.ActionDrop].Code != platform.KeyE {
		t.Fatal(r, s.p.Bindings.Keys)
	}
	if r := s.click("controls.reset"); !r.Rebound || s.p.Bindings != input.DefaultBindings() {
		t.Fatal("reset")
	}
	s.click("settings.back")
	s.click("controls.pads")
	s.click("bind.drop")
	if r := s.input(pad(3)); !r.Rebound || s.panel().Items[2].Text != "Drop · Y" {
		t.Fatal(r, s.panel().Items[2])
	}
	s.click("bind.drop")
	if s.input(pad(input.PadStart)); s.m.Screen() != ui.Pads {
		t.Fatal("Start did not cancel")
	}
}

func TestNoticeQueue(t *testing.T) {
	s := newScreens(t, "en")
	s.m.Warn("previous", "")
	s.m.Warn("software", "llvmpipe")
	s.press("", -1)
	s.at(ui.Notice, "notice.ok")
	if got := s.panel().Title; got != "Your last save was damaged" {
		t.Fatal(got)
	}
	s.press("activate", -1)
	if s.m.Screen() != ui.Main {
		t.Fatal("notice did not return")
	}
	s.press("", -1)
	if got := s.panel().Subtitle; got != "Drawing with llvmpipe. The game will run slowly." {
		t.Fatal(got)
	}
	s.press("resume", -1)
	s.click("menu.new")
	s.m.Warn("pad", "")
	if r := s.press("", -1); r.Command != session.Pause || s.m.Screen() != ui.Notice {
		t.Fatal("a notice in play must pause it", r)
	}
	if r := s.press("activate", -1); r.Command != session.Resume || s.m.Screen() != ui.Play {
		t.Fatal(r)
	}
}

func TestCreditsScroll(t *testing.T) {
	s := newScreens(t, "en")
	for i := range 30 {
		s.m.Licences = append(s.m.Licences, "line "+string(rune('a'+i%26)))
	}
	s.click("menu.credits")
	first := s.panel().Items[0].Text
	for range 600 {
		s.press("", -1)
	}
	if s.panel().Items[0].Text == first {
		t.Fatal("credits do not roll")
	}
	s.press("menu.up", -1)
	s.press("activate", -1)
	s.at(ui.Main, "menu.credits")
}

func TestMenuTickDoesNotAllocateInPlay(t *testing.T) {
	s := newScreens(t, "en")
	s.click("menu.new")
	if n := testing.AllocsPerRun(100, func() { s.press("", -1) }); n != 0 {
		t.Fatal("allocations", n)
	}
}

// A message over the main menu gives the focus back to Continue, never to New
// Game, which would offer to erase the save.
func TestNoticeKeepsContinueFocused(t *testing.T) {
	s := newScreens(t, "en")
	s.m.Saved = ui.GoodSave
	s.m.ShowMain()
	s.at(ui.Main, "menu.continue")
	s.m.Warn("software", "llvmpipe")
	s.press("", -1)
	s.at(ui.Notice, "notice.ok")
	s.press("activate", -1)
	s.at(ui.Main, "menu.continue")
}

func TestRaysRequireCompatibleQualityAndLighting(t *testing.T) {
	for _, lang := range []string{"en", "pt-BR"} {
		for i := range 3 {
			s := newScreens(t, lang)
			switch i {
			case 0:
				s.p.Preset = "Low"
			case 1:
				s.p.Shadows = false
			case 2:
				s.p.SSAO = false
			}
			s.click("menu.settings")
			s.click("settings.graphics")
			p := s.panel()
			if p.Subtitle == "" || !p.Items[0].Disabled || s.click("video.hardware").Changed || s.p.HardwareRayQueries {
				t.Fatal("inactive ray preference is editable", p)
			}
		}
	}
}
