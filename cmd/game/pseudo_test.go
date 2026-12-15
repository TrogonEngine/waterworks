package main

import (
	"fmt"
	"strings"
	"testing"

	"github.com/trogonengine/ui/widget"

	"github.com/trogonengine/core"
	viewui "github.com/trogonengine/core/contracts/ui"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
	menu "github.com/trogonengine/waterworks/game/ui"
)

// windows have the pixels of a point that the game uses for them: the least
// room there is, a handheld, a wide and a high one, and 4K.
var windows = []struct {
	width, height int
	scale         float32
}{{1280, 720, 1.5}, {1280, 800, 1}, {2560, 1080, 1.5}, {2560, 1080, 2.25}, {1080, 1920, 1080. / 1280 * 1.5}, {3840, 2160, 3}}

// Every text of every screen is translated, and fits with the longer text of
// the pseudo-locale and the largest UI scale.
func TestPseudoScreens(t *testing.T) {
	for _, lang := range []string{"en", "pt-BR"} {
		t.Run(lang, func(t *testing.T) {
			cat, bindings := longText(t, lang)
			prefs := settings.Defaults(lang)
			prefs.UIScale = 1.5
			h := newMenus(t)
			translated := func(texts ...string) {
				t.Helper()
				for _, s := range texts {
					if !strings.HasPrefix(s, "[") || !strings.HasSuffix(s, "~]") || strings.Contains(s, "{") {
						t.Errorf("untranslated or unexpanded %q", s)
					}
				}
			}
			show := func(name string, p viewui.Panel) {
				t.Helper()
				var packet viewui.Packet
				if !packet.Pack(p) || packet.Panel() != p {
					t.Fatal(name, "does not fit in a packet")
				}
				h.ShowPacket(&packet)
				if h.now == nil || h.Image() == nil {
					t.Fatal(name, "is not from a screen file")
				}
				translated(p.Title)
				for _, item := range p.Items[:p.Count] {
					if item.Kind != viewui.Progress {
						translated(item.Text)
					}
				}
				if problems := widget.LayoutProblems(h.now.screen); len(problems) > 0 {
					t.Errorf("%s: %v", name, problems)
				}
				shoot(t, h.Image(), "pseudo-"+lang+"-"+name)
				for _, w := range windows {
					h.Resize(w.width, w.height, w.scale)
					h.ShowPacket(&packet)
					if rows := h.menu.screen.Widget("rows").Children(); h.now == &h.menu && len(rows) != p.Count {
						t.Errorf("%s in %v has %d rows, want %d", name, w, len(rows), p.Count)
					}
					if problems := widget.LayoutProblems(h.now.screen); len(problems) > 0 {
						t.Errorf("%s in %v: %v", name, w, problems)
					}
					size, k := h.Image().Rect.Size(), h.PictureScale()
					if float32(size.X)*k > .94*float32(w.width) || float32(size.Y)*k > .94*float32(w.height) {
						t.Errorf("%s in %v: the canvas would make %v smaller", name, w, size)
					}
					shoot(t, h.Image(), fmt.Sprintf("%s-%s-%dx%d@%v", name, lang, w.width, w.height, w.scale))
				}
				h.Resize(1280, 720, 1)
			}
			var m menu.Menu
			press := func(action string, row int) {
				m.Tick(core.ActionSnapshot{Pressed: bindings.Action(action)}, bindings, &prefs, false, row)
			}
			open := func(name string, want menu.Screen) {
				t.Helper()
				if m.Screen() != want {
					t.Fatalf("%s is screen %v", name, m.Screen())
				}
				show(name, m.Panel(cat, prefs))
			}
			loading := menu.Loading(cat, .5)
			translated(loading.Subtitle)
			show("loading", loading)
			open("main", menu.Main)
			press("menu.click", 2)
			open("settings", menu.Settings)
			press("menu.click", 0)
			open("audio", menu.Audio)
			press("resume", -1)
			press("menu.click", 1)
			open("video", menu.Video)
			press("resume", -1)
			for row, page := range []menu.Screen{2: menu.Display, 3: menu.Controls, 4: menu.Language, 5: menu.Access, 6: menu.Graphics} {
				if page == 0 {
					continue
				}
				press("menu.click", row)
				open(fmt.Sprint("page", row), page)
				if page == menu.Controls {
					for i, column := range []menu.Screen{menu.Keys, menu.Pads} {
						press("menu.click", i)
						open(fmt.Sprint("bindings", i), column)
						press("menu.click", 0)
						open(fmt.Sprint("rebind", i), menu.Rebind)
						translated(m.Panel(cat, prefs).Subtitle)
						m = menu.Menu{}
						press("menu.click", 2)
						press("menu.click", row)
					}
				}
				press("resume", -1)
			}
			press("resume", -1)
			press("menu.click", 0)
			press("pause", -1)
			open("pause", menu.Paused)
			press("resume", -1)
			m.ShowDialogue(session.TenderGreeting)
			open("greeting", menu.Dialogue)
			press("activate", -1)
			m.ShowDialogue(session.TenderCode)
			open("code", menu.Dialogue)
			press("activate", -1)
			m.ReadBook()
			for page := range 3 {
				for _, offset := range []float32{0, 3} {
					m.ScrollBook(offset)
					open(fmt.Sprintf("book-%d-%v", page+1, offset), menu.Book)
					translated(m.Panel(cat, prefs).Subtitle)
				}
				press("menu.right", -1)
			}
			m.ShowLoadError()
			open("load-error", menu.LoadError)

			// The longest text of each line, for every device.
			hud := newHUD(t)
			c := client{locale: cat, hud: hud}
			c.loadHUD(bindings, nil)
			for _, s := range hud.texts[1:] {
				translated(s)
			}
			for device, label := range []string{"E", "M1", "A"} {
				drop := "Q"
				if label == "A" {
					drop = "X"
				}
				for _, key := range objectives {
					id := hud.Variant(key, device)
					if want := cat.Format(key, 0, map[string]string{"key": label, "drop": drop}); hud.texts[id] != want {
						t.Errorf("%s is %q for device %d, not %q", key, hud.texts[id], device, want)
					}
					if id == 0 || hud.Composite(&viewui.Packet{Objective: id, Prompt: id, Subtitle: id, Caption: id, Carried: menu.FuseIcon}) == nil {
						t.Fatal("missing HUD", key)
					}
					if problems := widget.LayoutProblems(hud.page.screen); len(problems) > 0 {
						t.Errorf("%s: %v", key, problems)
					}
				}
			}
		})
	}
}
