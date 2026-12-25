package main

import (
	"os"
	"testing"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/core/contracts/ui"
	"github.com/trogonengine/trogon/editor/ui/null"
	"github.com/trogonengine/trogon/render/window"
	"github.com/trogonengine/trogon/text"
	"github.com/trogonengine/waterworks/assets/loc"
	"github.com/trogonengine/waterworks/cmd/internal/gamepad"
	desktop "github.com/trogonengine/waterworks/cmd/internal/session"
	"github.com/trogonengine/waterworks/game/autopilot"
	"github.com/trogonengine/waterworks/game/input"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
	menu "github.com/trogonengine/waterworks/game/ui"
)

type nullGame struct {
	*client
	host null.Host
	t    *testing.T
}

// Exercise the real input fan-out and client controls. The window object
// supplies the unfocused state for prepareUI. No window driver is run.
func newNullGame(t *testing.T, lang string) *nullGame {
	t.Helper()
	return newNullGameWith(t, lang, nil, nil)
}

// newNullGameWith also plugs in the device plugins that are not nil.
func newNullGameWith(t *testing.T, lang string, pads *gamepad.Plugin, desk *desktop.Plugin) *nullGame {
	t.Helper()
	prefs := settings.Defaults(lang)
	s, err := session.NewStreaming(42, prefs)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	cat, err := text.Load(loc.Files, lang, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	var plugins []core.Plugin
	if pads != nil {
		plugins = append(plugins, pads)
	}
	if desk != nil {
		plugins = append(plugins, desk)
	}
	a := core.NewApp(plugins...)
	c := &client{sim: s, prefs: prefs, locale: cat, app: a, click: -1, dev: &development{}, window: window.New(window.Config{})}
	if err := input.Install(a); err != nil {
		t.Fatal(err)
	}
	if err := input.InstallMenu(a, func() bool { return c.menu.Screen() != menu.Play }, &c.menuActions); err != nil {
		t.Fatal(err)
	}
	if err := a.AddSystem(core.FixedUpdate, core.System{
		Name: "client.controls", After: []string{input.SystemName},
		ReadsRes:  core.Types(core.T[*core.InputSnapshot](), core.T[*core.ActionSnapshot]()),
		WritesRes: core.Types(core.T[*core.ActionMap]()), Run: c.tick,
	}); err != nil {
		t.Fatal(err)
	}
	if len(plugins) > 0 {
		if err := installDevices(a, c, pads, desk); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := a.Shutdown(); err != nil {
			t.Error(err)
		}
	})
	g := &nullGame{client: c, t: t}
	c.panel, c.hud = &g.host, newHUD(t)
	c.loadHUD(a.MustResource[*core.ActionMap](), nil)
	return g
}

func (g *nullGame) step(events ...core.InputEvent) {
	g.t.Helper()
	for _, e := range events {
		e.Source = core.SourceAgent
		if !g.app.Input().Push(e) {
			g.t.Fatalf("rejected %+v", e)
		}
	}
	if err := (core.ManualDriver{}).Step(g.app); err != nil {
		g.t.Fatal(err)
	}
	g.pollAutosave() // client.menu does this in a frame
	g.redrawTexts()
	g.prepareUI()
	if g.err != nil {
		g.t.Fatal(g.err)
	}
	g.panel.ShowPacket(&g.screen)
	g.click = -1
}

func (g *nullGame) tap(device core.InputDevice, code uint16) {
	g.t.Helper()
	g.step(core.InputEvent{Kind: core.InputPress, Device: device, Code: code}, core.InputEvent{Kind: core.InputRelease, Device: device, Code: code})
}

func (g *nullGame) key(code uint16) { g.t.Helper(); g.tap(core.DeviceKeyboard, code) }
func (g *nullGame) pad(code uint16) { g.t.Helper(); g.tap(core.DeviceGamepad, code) }

// Null has no pixel coordinates. Supply the row a pointer hit would return.
func (g *nullGame) clickRow(row int) { g.t.Helper(); g.click = row; g.tap(core.DeviceMouse, 0) }

func (g *nullGame) expect(screen menu.Screen, focus string, count int) {
	g.t.Helper()
	p := g.host.Panel
	if g.menu.Screen() != screen || g.host.Packet.HasHUD() ||
		p.Title == "" || p.Count != count || p.Focus < 0 || p.Focus >= count || p.Action(p.Focus) != focus {
		g.t.Fatalf("want screen %d focus %q, got %d %+v", screen, focus, g.menu.Screen(), p)
	}
	for _, item := range p.Items[:p.Count] {
		if item.Text == "" || item.Text == item.Key {
			g.t.Fatalf("untranslated row %+v", item)
		}
	}
}

func (g *nullGame) expectHUD(key string, icon ui.IconID) {
	g.t.Helper()
	// Objective and carried item travel beside the panel in the packet.
	id := g.hud.Variant(key, int(g.prompts.Device))
	if g.menu.Screen() != menu.Play || g.host.Panel != (ui.Panel{}) || g.sim.Paused() ||
		id == 0 || g.host.Packet.Objective != id || g.host.Packet.Carried != icon {
		g.t.Fatalf("want HUD %s/%d, got screen %d objective %d icon %d paused %v", key, icon, g.menu.Screen(), g.host.Packet.Objective, g.host.Packet.Carried, g.sim.Paused())
	}
}

func TestNullGameScreens(t *testing.T) {
	for _, lang := range []string{"en", "pt-BR"} {
		t.Run(lang+"/menus", func(t *testing.T) { testNullMenus(t, newNullGame(t, lang)) })
		t.Run(lang+"/retry", func(t *testing.T) { testNullRetry(t, newNullGame(t, lang)) })
		t.Run(lang+"/dialogue", func(t *testing.T) { testNullDialogue(t, newNullGame(t, lang)) })
	}
}

func testNullMenus(t *testing.T, g *nullGame) {
	g.loading = &startupLoad{}
	for _, v := range []float32{0, .5, 1} {
		g.loading.progress = v
		g.key(platform.KeyEnter)
		p := g.host.Panel
		if p.Title != g.locale.Format("loading.title", 0, nil) || p.Subtitle != g.locale.Format("loading.tip", 0, nil) {
			t.Fatal("loading labels", p)
		}
		bar := p.Items[0]
		if p.Focus != -1 || p.Count != 1 || bar.Kind != ui.Progress || !bar.Disabled || bar.Value != v {
			t.Fatal("loading bar", p)
		}
		if g.sim.Tick() != 0 || g.menu.Screen() != menu.Main {
			t.Fatal("Enter started play while loading")
		}
	}
	g.loading = nil
	g.step()
	g.expect(menu.Main, "menu.new", 5)
	g.key(platform.KeyDown)
	g.key(platform.KeyEnter)
	g.expect(menu.Settings, "settings.audio", 8)
	g.pad(13)
	g.pad(0)
	g.expect(menu.Video, "video.Default", 10)
	for i, name := range []string{"Low", "Default", "High"} {
		g.clickRow(i)
		g.expect(menu.Video, "video."+name, 10)
		if g.prefs.Preset != name || g.host.Panel.Items[i].Value != 1 {
			t.Fatal(name)
		}
	}
	g.clickRow(3)
	g.expect(menu.Video, "video.aa.off", 10)
	g.clickRow(8)
	g.clickRow(9)
	g.expect(menu.Settings, "settings.video", 8)
	g.clickRow(2)
	for _, scale := range []float32{1.25, 1.5, 1} {
		g.clickRow(6)
		if g.prefs.UIScale != scale || g.host.Panel.Items[6].Value != scale {
			t.Fatal("scale", scale)
		}
	}
	g.clickRow(8) // the scale is back where it was, so nothing to keep
	g.expect(menu.Settings, "settings.display", 8)
	g.key(platform.KeyEscape)
	g.expect(menu.Main, "menu.settings", 5)
	g.clickRow(0)
	g.expectHUD("hud.breaker", 0)
	if g.sim.Tick() != 0 {
		t.Fatal("menu advanced session")
	}
	start := g.sim.Position()
	g.step(core.InputEvent{Kind: core.InputPress, Device: core.DeviceKeyboard, Code: platform.KeyW})
	g.step(core.InputEvent{Kind: core.InputRelease, Device: core.DeviceKeyboard, Code: platform.KeyW})
	if g.sim.Position() == start {
		t.Fatal("HUD captured movement")
	}
	g.key(platform.KeyEscape)
	g.expect(menu.Paused, "pause.resume", 5)
	if !g.sim.Paused() {
		t.Fatal("not paused")
	}
	frozen := g.sim.SimulationTick()
	g.clickRow(2)
	g.pad(0)
	for i, key := range []string{"audio.master", "audio.music", "audio.sfx", "audio.ui", "audio.voice"} {
		g.pad(14)
		g.expect(menu.Audio, key, 7)
		if item := g.host.Panel.Items[i]; item.Kind != ui.Slider || item.Value != .95 {
			t.Fatal(item)
		}
		g.key(platform.KeyRight)
		if g.host.Panel.Items[i].Value != 1 {
			t.Fatal("volume", key)
		}
		g.key(platform.KeyDown)
	}
	g.pad(0)
	if g.prefs.MuteUnfocused || g.host.Panel.Items[5].Value != 0 {
		t.Fatal("mute")
	}
	g.clickRow(6)
	g.expect(menu.Settings, "settings.audio", 8)
	g.row("settings.back")
	g.expect(menu.Paused, "menu.settings", 5)
	if !g.sim.Paused() || g.sim.SimulationTick() != frozen {
		t.Fatal("simulation advanced in settings")
	}
	g.pad(1)
	g.expectHUD("hud.breaker", 0)
	g.step(core.InputEvent{Kind: core.InputFocus, X: 0})
	g.expect(menu.Paused, "pause.resume", 5)
	g.step(core.InputEvent{Kind: core.InputFocus, X: 1})
	g.key(platform.KeyEnter)
	g.expectHUD("hud.breaker", 0)
	g.key(platform.KeyEscape)
	g.key(platform.KeyUp)
	g.expect(menu.Paused, "menu.quit", 5)
	g.key(platform.KeyEnter)
	g.expect(menu.Confirm, "confirm.quit.save", 3)
	g.clickRow(2)
	g.expect(menu.Paused, "menu.quit", 5)
	g.key(platform.KeyEnter)
	g.key(platform.KeyEnter)
	if !g.app.QuitRequested() {
		t.Fatal("pause quit")
	}
}

func (g *nullGame) walkTo(assert string) {
	g.t.Helper()
	f, err := os.Open("../../testdata/scenarios/refgame/slice.json")
	if err != nil {
		g.t.Fatal(err)
	}
	defer f.Close()
	sc, err := autopilot.Parse(f)
	if err != nil {
		g.t.Fatal(err)
	}
	for i, step := range sc.Steps {
		if step.Assert == assert {
			sc.Steps = sc.Steps[:i+1]
			// Leave the plate request pending to exercise failure and retry.
			p := autopilot.Pilot{Session: g.sim, Step: g.sim.Step}
			if assert != "plate" {
				p = autopilot.Offline(g.sim, g.sim.Step)
			}
			if err := p.Run(sc, false); err != nil {
				g.t.Fatal(err)
			}
			return
		}
	}
	g.t.Fatal("missing waypoint", assert)
}

func testNullRetry(t *testing.T, g *nullGame) {
	g.key(platform.KeyEnter)
	g.walkTo("plate")
	for range 31 {
		g.step()
	}
	g.expectHUD("hud.loading", 0)
	for attempt := range 2 {
		req, ok := g.sim.PendingRoom()
		if !ok {
			t.Fatal("missing room request")
		}
		g.loader = roomLoader{request: req, ready: session.FailSluice}
		g.step()
		g.expect(menu.LoadError, "load.retry", 2)
		if !g.sim.RoomFailed() || !g.sim.Paused() {
			t.Fatal("expected paused error")
		}
		g.key(platform.KeyEscape)
		g.expect(menu.LoadError, "load.retry", 2)
		if attempt == 0 {
			g.pad(0)
			if next, ok := g.sim.PendingRoom(); !ok || next.Same(req) || g.sim.Paused() || g.menu.Screen() != menu.Play {
				t.Fatal("retry did not restart")
			}
		} else {
			g.clickRow(1)
			g.expect(menu.Main, "menu.new", 5)
			if g.sim.RoomFailed() || g.sim.Paused() || g.sim.Hall().Powered {
				t.Fatal("level reset")
			}
		}
	}
	g.clickRow(4)
	if !g.app.QuitRequested() {
		t.Fatal("main quit")
	}
}

func testNullDialogue(t *testing.T, g *nullGame) {
	g.key(platform.KeyEnter)
	g.walkTo("socket")
	for range 30 {
		g.step()
		if g.menu.Screen() == menu.Dialogue {
			break
		}
	}
	g.expect(menu.Dialogue, "dialogue.continue", 2)
	if g.sim.ActiveDialogue() != session.TenderGreeting || g.host.Panel.Items[0].Key != "dialogue.greeting" {
		t.Fatal("greeting")
	}
	frozen := g.sim.SimulationTick()
	g.key(platform.KeyE)
	g.clickRow(0)
	if !g.sim.Paused() || g.sim.SimulationTick() != frozen {
		t.Fatal("dialogue leaked input")
	}
	g.pad(0)
	g.expectHUD("hud.socket", menu.FuseIcon)
	if g.host.Packet.Prompt != g.hud.Variant("hud.insert", int(core.DeviceGamepad)) || g.host.Packet.Subtitle != g.hud.ID("dialogue.greeting") {
		t.Fatal("missing gamepad prompt or greeting")
	}
	g.key(platform.KeyE)
	g.step()
	g.expect(menu.Dialogue, "dialogue.continue", 3)
	if g.sim.ActiveDialogue() != session.TenderCode || g.host.Panel.Items[1].Key != "hud.store" {
		t.Fatal("code")
	}
	if g.prefs.Language == "en" {
		g.clickRow(2)
	} else {
		g.key(platform.KeyEscape)
	}
	g.expectHUD("hud.running", 0)
	if g.host.Packet.Subtitle != g.hud.ID("hud.store") || g.host.Packet.Prompt != 0 {
		t.Fatal("expected the sample code without a stale prompt")
	}
	for range 240 {
		g.step()
	}
	if g.host.Packet.Subtitle != 0 {
		t.Fatal("stale subtitle")
	}
}
