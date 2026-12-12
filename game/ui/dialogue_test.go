package ui_test

import (
	"strings"
	"testing"

	panel "github.com/trogonengine/trogon/contracts/ui"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/plugins/text"
	"github.com/trogonengine/waterworks/assets/loc"
	"github.com/trogonengine/waterworks/game/input"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
	"github.com/trogonengine/waterworks/game/ui"
)

func TestDialoguePanel(t *testing.T) {
	app := core.NewApp()
	if err := input.Install(app); err != nil {
		t.Fatal(err)
	}
	bindings := app.MustResource[*core.ActionMap]()
	for _, lang := range []string{"en", "pt-BR"} {
		t.Run(lang, func(t *testing.T) {
			cat, err := text.Load(loc.Files, lang, false, nil)
			if err != nil {
				t.Fatal(err)
			}
			prefs := settings.Defaults(lang)
			var m ui.Menu
			press := func(name string, click int, lost bool) ui.Result {
				return m.Tick(core.ActionSnapshot{Pressed: bindings.Action(name)}, bindings, &prefs, lost, click)
			}
			if m.ShowDialogue(session.TenderGreeting).Command != session.None || !press("activate", -1, false).Start {
				t.Fatal("must begin in Play")
			}
			if m.ShowDialogue(0).Command != session.None || m.Screen() != ui.Play {
				t.Fatal("empty cue")
			}
			for i, line := range []session.TenderLine{session.TenderGreeting, session.TenderCode} {
				if m.ShowDialogue(line).Command != session.BeginDialogue || m.Screen() != ui.Dialogue {
					t.Fatal("missing dialogue")
				}
				if m.ShowDialogue(session.TenderCode).Command != session.None || m.ReadBook().Command != session.None {
					t.Fatal("nested modal")
				}
				p := m.Panel(cat, prefs)
				var packet panel.Packet
				if p.Count != 2+i || p.Focus != p.Count-1 || !packet.Pack(p) || packet.Panel() != p || p.Title != cat.Format("dialogue.tender", 0, nil) {
					t.Fatal(p)
				}
				for j, row := range p.Items[:p.Focus] {
					want := panel.Label
					if j == 0 {
						want = panel.RichText
					}
					if row.Kind != want || !row.Disabled || row.Text == "" || row.Text == row.Key {
						t.Fatal(row)
					}
				}
				if line == session.TenderCode && p.Items[1].Text != cat.Format("hud.store", 0, nil) {
					t.Fatal("missing store code")
				}
				next := p.Items[p.Focus]
				if next.Kind != panel.Button || next.Disabled || !strings.Contains(next.Text, "Enter / A") {
					t.Fatal(next)
				}
				press("activate", -1, true)
				press("menu.down", -1, false)
				press("menu.click", 0, false)
				if m.Screen() != ui.Dialogue || m.Panel(cat, prefs) != p {
					t.Fatal("unexpected navigation")
				}
				if press("menu.click", p.Focus, false).Command != session.Resume || m.Screen() != ui.Play {
					t.Fatal("continue")
				}
			}
			m.ShowDialogue(session.TenderGreeting)
			if press("resume", -1, false).Command != session.Resume || m.Screen() != ui.Play {
				t.Fatal("back")
			}
		})
	}
}
