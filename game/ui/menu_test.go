package ui_test

import (
	"testing"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/editor/ui/null"
	"github.com/trogonengine/trogon/text"
	"github.com/trogonengine/waterworks/assets/loc"
	"github.com/trogonengine/waterworks/game/input"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
	"github.com/trogonengine/waterworks/game/ui"
)

func TestPauseFocusNavigation(t *testing.T) {
	app := core.NewApp()
	if err := input.Install(app); err != nil {
		t.Fatal(err)
	}
	a := app.MustResource[*core.ActionMap]()
	p := settings.Defaults("en")
	c, err := text.Load(loc.Files, "en", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	var m ui.Menu
	var h null.Host
	var tick uint64
	press := func(name string) ui.Result {
		t.Helper()
		tick++
		r := m.Tick(core.ActionSnapshot{Tick: tick, Pressed: a.Action(name)}, a, &p, false, -1)
		h.Show(m.Panel(c, p))
		return r
	}
	if !press("activate").Start || m.Screen() != ui.Play {
		t.Fatal("start")
	}
	if press("pause").Command != session.Pause || m.Screen() != ui.Paused {
		t.Fatal("pause")
	}
	press("menu.up")
	if h.Panel.Focus != 4 {
		t.Fatal(h.Panel)
	}
	press("menu.up")
	press("menu.up")
	press("activate")
	if m.Screen() != ui.Settings {
		t.Fatal("settings")
	}
	press("activate")
	if m.Screen() != ui.Audio {
		t.Fatal("settings")
	}
	for i := 0; i < 5; i++ {
		if h.Panel.Focus != i {
			t.Fatal(h.Panel)
		}
		if r := press("menu.left"); !r.Changed || r.Value != .95 {
			t.Fatal(r)
		}
		press("menu.down")
	}
	press("activate")
	if p.MuteUnfocused {
		t.Fatal("mute toggle")
	}
	press("menu.down")
	press("activate")
	if m.Screen() != ui.Settings || h.Panel.Focus != 0 {
		t.Fatal("audio back")
	}
	press("resume")
	if h.Panel.Focus != 2 || m.Screen() != ui.Paused {
		t.Fatal("back")
	}
	if press("resume").Command != session.Resume || m.Screen() != ui.Play {
		t.Fatal("resume")
	}
}

func TestVideoPresets(t *testing.T) {
	app := core.NewApp()
	if err := input.Install(app); err != nil {
		t.Fatal(err)
	}
	a := app.MustResource[*core.ActionMap]()
	for _, lang := range []string{"en", "pt-BR"} {
		c, err := text.Load(loc.Files, lang, false, nil)
		if err != nil {
			t.Fatal(err)
		}
		p := settings.Defaults(lang)
		var m ui.Menu
		press := func(name string, row int) ui.Result {
			return m.Tick(core.ActionSnapshot{Pressed: a.Action(name)}, a, &p, false, row)
		}
		press("menu.click", 2)
		press("menu.click", 1)
		if m.Screen() != ui.Video || m.Panel(c, p).Focus != 1 {
			t.Fatal(m.Panel(c, p))
		}
		for i, want := range []string{"Low", "Default", "High"} {
			if !press("menu.click", i).Changed || p.Preset != want {
				t.Fatal(lang, want)
			}
			panel := m.Panel(c, p)
			for j := range 3 {
				item := panel.Items[j]
				if (item.Value == 1) != (i == j) || item.Text == item.Key || item.Text == "" {
					t.Fatal(panel)
				}
			}
			if press("activate", -1).Changed {
				t.Fatal("unchanged preset")
			}
		}
		for _, want := range []string{"off", "fxaa", "msaa4x", "auto"} {
			if !press("menu.click", 3).Changed || p.AntiAliasing != want {
				t.Fatal("anti-aliasing", want, p)
			}
			item := m.Panel(c, p).Items[3]
			if item.Key != "video.aa."+want || item.Text == "" || item.Text == item.Key {
				t.Fatal(lang, item)
			}
		}
		m.NoMSAA = true
		if !press("menu.left", -1).Changed || p.AntiAliasing != "fxaa" || !press("menu.right", -1).Changed || p.AntiAliasing != "auto" {
			t.Fatal("software AA modes", p)
		}
		press("menu.click", 8) // keep
		press("resume", -1)
		if m.Screen() != ui.Settings || m.Panel(c, p).Focus != 1 {
			t.Fatal("lost video focus")
		}
		press("menu.click", 2)
		for _, want := range []float32{1.25, 1.5, 1} {
			if !press("menu.click", 6).Changed || p.UIScale != want || p.Preset != "High" || p.UI != 1 {
				t.Fatal("scale", p)
			}
			item := m.Panel(c, p).Items[6]
			if item.Text == item.Key || item.Value != want {
				t.Fatal(item)
			}
		}
		if press("menu.left", -1).Changed || !press("menu.right", -1).Changed || p.UIScale != 1.25 {
			t.Fatal("directional scale", p)
		}
		press("menu.click", 7)
		press("menu.click", 8)
		press("menu.click", 7)
		if m.Screen() != ui.Main || m.Panel(c, p).Focus != 2 {
			t.Fatal("lost main focus", m.Screen())
		}
	}
}

func TestMenuRepeat(t *testing.T) {
	app := core.NewApp()
	if err := input.Install(app); err != nil {
		t.Fatal(err)
	}
	a := app.MustResource[*core.ActionMap]()
	p := settings.Defaults("en")
	c, err := text.Load(loc.Files, "en", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	var m ui.Menu
	for i := range 31 {
		m.Tick(core.ActionSnapshot{Tick: uint64(i + 1), Down: a.Action("menu.down")}, a, &p, false, -1)
		want := 2 // Continue is disabled without a save
		if i >= 24 {
			want = 3
		}
		if i >= 30 {
			want = 4
		}
		if focus := m.Panel(c, p).Focus; focus != want {
			t.Fatal(i, focus)
		}
	}
}

func TestBookReader(t *testing.T) {
	app := core.NewApp()
	if err := input.Install(app); err != nil {
		t.Fatal(err)
	}
	a := app.MustResource[*core.ActionMap]()
	for _, lang := range []string{"en", "pt-BR"} {
		p := settings.Defaults(lang)
		c, err := text.Load(loc.Files, lang, false, nil)
		if err != nil {
			t.Fatal(err)
		}
		var m ui.Menu
		press := func(name string, click int) ui.Result {
			return m.Tick(core.ActionSnapshot{Pressed: a.Action(name)}, a, &p, false, click)
		}
		press("activate", -1)
		if m.ReadBook().Command != session.Pause {
			t.Fatal("book did not pause play")
		}
		for i, page := range []string{"1", "2", "3"} {
			panel := m.Panel(c, p)
			if panel.Items[0].Key != "book."+page+".1" || panel.Items[0].Text == "" || panel.Count != 6 {
				t.Fatal(panel)
			}
			for range 5 {
				press("menu.down", -1)
			}
			panel = m.Panel(c, p)
			if panel.Items[2].Key != "book."+page+".6" {
				t.Fatal(panel)
			}
			press("menu.up", -1)
			if m.Panel(c, p).Items[0].Key != "book."+page+".3" {
				t.Fatal("scroll up")
			}
			if i == 0 {
				press("menu.right", -1)
			} else if i == 1 {
				press("menu.click", 4)
			}
		}
		press("menu.click", 3)
		if m.Panel(c, p).Items[0].Key != "book.2.1" || press("resume", -1).Command != session.Resume || m.Screen() != ui.Play {
			t.Fatal("previous or resume")
		}
	}
}

func TestBookFractionalScroll(t *testing.T) {
	app := core.NewApp()
	if err := input.Install(app); err != nil {
		t.Fatal(err)
	}
	a := app.MustResource[*core.ActionMap]()
	c, err := text.Load(loc.Files, "pt-BR", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	p := settings.Defaults("pt-BR")
	var m ui.Menu
	press := func(name string) { m.Tick(core.ActionSnapshot{Pressed: a.Action(name)}, a, &p, false, -1) }
	check := func(delta float32, want int) {
		t.Helper()
		m.ScrollBook(delta)
		d := m.Panel(c, p).Document
		if d.Offset != want || d.Total != 6 || d.Visible != 3 {
			t.Fatal(delta, d)
		}
	}
	press("activate")
	m.ReadBook()
	check(-.75, 0)
	check(.5, 0)
	check(.5, 1)
	check(100, 3)
	check(-1, 2)
	check(-.5, 2)
	press("menu.right")
	check(.75, 0)
	m.Tick(core.ActionSnapshot{}, a, &p, true, -1)
	check(.25, 0)
	check(.75, 1)
	check(.75, 1)
	press("resume")
	m.ScrollBook(3)
	m.ReadBook()
	check(.25, 0)
}

func TestAudioPreviewGain(t *testing.T) {
	app := core.NewApp()
	if err := input.Install(app); err != nil {
		t.Fatal(err)
	}
	a := app.MustResource[*core.ActionMap]()
	p := settings.Defaults("en")
	p.Master, p.Music, p.SFX, p.UI, p.Voice = .5, .8, .6, .4, .2
	var m ui.Menu
	press := func(name string, row int) ui.Result {
		return m.Tick(core.ActionSnapshot{Pressed: a.Action(name)}, a, &p, false, row)
	}
	press("menu.click", 2)
	press("menu.click", 0)
	before := p
	for i, want := range []float32{.5, .4, .3, .2, .1} {
		r := press("menu.click", i)
		if !r.Preview || r.PreviewGain != want || r.Command != session.None || r.Changed || p != before {
			t.Fatalf("row %d, want gain %g without an edit, got %+v", i, want, r)
		}
	}
	p.Voice = .05
	if r := press("menu.left", -1); !r.Preview || r.PreviewGain != 0 || !r.Changed || r.Command != session.Voice || p.Voice != 0 {
		t.Fatal("zero must silence the previous preview", r)
	}
	if r := press("menu.left", -1); r.Changed || r.Command != session.None {
		t.Fatal("clamp generated another command", r)
	}
	p.Master = 0
	if r := press("menu.click", 2); !r.Preview || r.PreviewGain != 0 {
		t.Fatal("preview bypassed master mute", r)
	}
	if r := press("menu.click", 5); r.Preview {
		t.Fatal("toggle played a tone", r)
	}
}
