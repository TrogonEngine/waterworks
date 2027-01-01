package main

import (
	"bytes"
	"image"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/core/contracts/ui"
	"github.com/trogonengine/waterworks/game/input"
	"github.com/trogonengine/waterworks/game/settings"
	menu "github.com/trogonengine/waterworks/game/ui"
)

func useGameHUD(g *nullGame) *gameHUD {
	h := &gameHUD{hudScreen: newHUD(g.t)}
	g.hud = h
	g.loadHUD(g.app.MustResource[*core.ActionMap](), nil)
	g.shown = g.prefs
	return h
}

// The language applies while the settings are open, without a restart.
func TestLanguageSwitchRelayout(t *testing.T) {
	g := newNullGame(t, "en")
	h := useGameHUD(g)
	line := func(h *gameHUD) *image.RGBA {
		return h.Composite(&ui.Packet{Objective: h.ID("hud.north"), Subtitle: h.ID("dialogue.greeting")})
	}
	english := line(h)
	g.step()
	g.row("menu.settings")
	g.row("settings.language")
	g.expect(menu.Language, "language.en", 3)
	g.row("language.pt-BR")
	if g.prefs.Language != "pt-BR" || g.host.Panel.Title != "Idioma" || g.host.Panel.Items[1].Value != 1 {
		t.Fatal(g.host.Panel)
	}
	// The HUD is the one of a game that started in Portuguese.
	if now := line(h); bytes.Equal(now.Pix, english.Pix) || !bytes.Equal(now.Pix, line(useGameHUD(newNullGame(t, "pt-BR"))).Pix) {
		t.Fatal("the HUD kept the English texts or their layout")
	}
	g.row("language.en")
	if g.host.Panel.Title != "Language" {
		t.Fatal(g.host.Panel.Title)
	}
}

// A new button works in play at once and shows in the prompts.
func TestRebindInGame(t *testing.T) {
	g := newNullGame(t, "en")
	useGameHUD(g)
	g.key(platform.KeyEnter)
	g.key(platform.KeyEscape)
	g.row("menu.settings")
	g.row("settings.controls")
	g.row("controls.keys")
	g.row("bind.move.forward")
	if g.menu.Screen() != menu.Rebind {
		t.Fatal("no prompt", g.menu.Screen())
	}
	// Enter would activate a row. The prompt must take it as a button.
	g.key(platform.KeyDown)
	g.expect(menu.Keys, "bind.move.forward", input.ActionCount+2)
	if got := g.host.Panel.Items[0].Text; got != "Walk forward · ↓" {
		t.Fatal(got)
	}
	for range 4 {
		g.key(platform.KeyEscape)
	}
	if g.menu.Screen() != menu.Play {
		t.Fatal(g.menu.Screen())
	}
	start := g.sim.Position()
	g.walk(10)
	if g.sim.Position() != start {
		t.Fatal("the old key still moves")
	}
	g.step(core.InputEvent{Kind: core.InputPress, Device: core.DeviceKeyboard, Code: platform.KeyDown})
	for range 10 {
		g.step()
	}
	if g.sim.Position() == start {
		t.Fatal("the new key does not move")
	}
}

func inkRows(img *image.RGBA) (n int) {
	for y := range img.Rect.Dy() {
		for x := range img.Rect.Dx() {
			if img.RGBAAt(x, y).R > 0xc0 {
				n++
				break
			}
		}
	}
	return n
}

func TestSubtitleStyle(t *testing.T) {
	g := newNullGame(t, "en")
	h := useGameHUD(g)
	packet := ui.Packet{Objective: h.ID("hud.socket"), Subtitle: h.ID("dialogue.greeting")}
	subtitle := ui.Packet{Subtitle: packet.Subtitle}
	plain := inkRows(h.Composite(&subtitle))
	for _, size := range []float32{1.5, 2} {
		g.prefs.SubtitleSize = size
		h.style(g.prefs.Access, g.locale.Format)
		if got := inkRows(h.Composite(&subtitle)); float32(got) < float32(plain)*size*.85 {
			t.Errorf("size %g: text %d px high, was %d", size, got, plain)
		}
	}
	full := h.Composite(&packet)
	if full != h.Composite(&packet) {
		t.Fatal("an unchanged HUD was drawn again")
	}
	if full.Rect.Dx() > 1280 {
		t.Fatal("wider than the canvas", full.Rect)
	}
	if h.Composite(&ui.Packet{Objective: packet.Objective}) == full {
		t.Fatal("the subtitle stayed")
	}
	corner := func() uint8 {
		img := h.Composite(&subtitle)
		return img.RGBAAt(img.Rect.Dx()/2, img.Rect.Dy()-2).A
	}
	if corner() == 0 {
		t.Fatal("no background")
	}
	g.prefs.SubtitleBackground = false
	h.style(g.prefs.Access, g.locale.Format)
	if corner() != 0 {
		t.Fatal("background still drawn")
	}
	if inkRows(h.Composite(&subtitle)) == 0 {
		t.Fatal("no text")
	}
}

// Texts that have to be shaped go to the toolkit's HUD, with the same
// subtitle style and the pictures of the screen file.
func TestHUDShapedText(t *testing.T) {
	h := &gameHUD{hudScreen: newHUD(t)}
	keys := []string{"hud.socket", "dialogue.greeting"}
	load := func(text string) {
		h.Load(keys, func(string, int, map[string]string) string { return text }, nil)
	}
	load("\u0627\u0628\u062f\u0623")
	if h.shaped == nil || h.ID("hud.socket") == 0 {
		t.Fatal("Arabic is not from the HUD that shapes it")
	}
	packet := ui.Packet{Objective: h.ID("hud.socket")}
	empty := bytes.Clone(h.Composite(&packet).Pix)
	if !bytes.Equal(empty, h.shaped.Composite(&packet).Pix) {
		t.Fatal("not the picture of that HUD")
	}
	packet.Carried = menu.FuseIcon
	if bytes.Equal(h.Composite(&packet).Pix, empty) {
		t.Fatal("what is carried does not show")
	}
	h.style(settings.Access{SubtitleSize: 2, SubtitleBackground: true}, func(string, int, map[string]string) string { return "\u0627\u0628\u062f\u0623" })
	if img := h.Composite(&ui.Packet{Subtitle: h.ID("dialogue.greeting")}); img == nil || inkRows(img) == 0 {
		t.Fatal("no large subtitle")
	}
	load("Start")
	if h.shaped != nil || h.Composite(&ui.Packet{Objective: h.ID("hud.socket")}).Rect.Dx() != hudWidth {
		t.Fatal("the screen file does not come back")
	}
}

func TestCaptionsAndMotionSettings(t *testing.T) {
	g := newNullGame(t, "en")
	g.key(platform.KeyEnter)
	for range fadeTicks + 2 {
		g.step()
	}
	g.caption = hudCue{"hud.breakerClick", g.sim.SimulationTick()}
	g.prepareHUD()
	if g.screen.Caption == 0 {
		t.Fatal("no caption")
	}
	g.prefs.Captions = false
	if g.prepareHUD(); g.screen.Caption != 0 {
		t.Fatal("caption shown with captions off")
	}
	g = newNullGame(t, "en")
	g.prefs.ReducedMotion = true
	g.key(platform.KeyEnter)
	g.prepareHUD()
	if g.screen.Fade != 0 {
		t.Fatal("the HUD still fades in")
	}
}

func TestCreditLines(t *testing.T) {
	lines, err := creditLines()
	if err != nil {
		t.Fatal(err)
	}
	all := strings.Join(lines, "\n")
	for _, want := range []string{"The Inter Project Authors", "OFL-1.1"} {
		if !strings.Contains(all, want) {
			t.Errorf("credits lack %q", want)
		}
	}
}

func TestFrameCap(t *testing.T) {
	for _, tt := range []struct {
		cap, battery int
		screen       menu.Screen
		onBattery    bool
		want         int
	}{
		{0, 30, menu.Play, false, 0},
		{144, 30, menu.Play, false, 144},
		{144, 30, menu.Play, true, 30},
		{0, 30, menu.Play, true, 30},
		{24, 30, menu.Play, true, 24},
		{144, 0, menu.Play, true, 144}, // the player turned the battery cap off
		{0, 30, menu.Main, false, 60},
		{144, 30, menu.Settings, false, 60},
		{30, 0, menu.Paused, false, 30},
		{0, 30, menu.Paused, true, 30},
		{0, 0, menu.Dialogue, false, 0},
	} {
		got := frameCap(settings.Video{FrameCap: tt.cap, BatteryCap: tt.battery}, tt.screen, tt.onBattery)
		if got != tt.want {
			t.Errorf("%+v: got %d", tt, got)
		}
	}
}
