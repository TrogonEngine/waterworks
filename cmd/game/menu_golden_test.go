package main

import (
	"flag"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/trogonengine/trogon/core"
	contract "github.com/trogonengine/trogon/core/contracts/ui"
	"github.com/trogonengine/trogon/text"
	"github.com/trogonengine/trogon/text/shape"
	"github.com/trogonengine/waterworks/assets/loc"
	"github.com/trogonengine/waterworks/game/input"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
	menu "github.com/trogonengine/waterworks/game/ui"
)

var updateMenus = flag.Bool("update-menus", false, "write testdata/golden/ui again")

// sameImage compares with a committed reference. Text is rasterized on the
// CPU, so only a rounding difference between processors is allowed.
func sameImage(t *testing.T, name string, img *image.RGBA) {
	t.Helper()
	file := filepath.Join("..", "..", "testdata", "golden", "ui", name+".png")
	if *updateMenus {
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		f, err := os.Create(file)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(f, img); err != nil {
			t.Fatal(err)
		}
		return
	}
	f, err := os.Open(file)
	if err != nil {
		t.Error(err)
		return
	}
	defer f.Close()
	decoded, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	want := image.NewRGBA(decoded.Bounds())
	draw.Draw(want, want.Rect, decoded, want.Rect.Min, draw.Src)
	if want.Rect != img.Rect {
		t.Errorf("%s is %v, the reference %v", name, img.Rect, want.Rect)
		return
	}
	worst, off := 0, 0
	for i, v := range img.Pix {
		d := int(v) - int(want.Pix[i])
		if d = max(d, -d); d > 2 {
			off++
		}
		worst = max(worst, d)
	}
	if off > 0 {
		t.Errorf("%s: %d values differ by more than 2, the worst by %d", name, off, worst)
	}
}

// TestMenuGoldens draws every screen a player can reach from a menu, in
// both shipped languages. TestPseudoScreens checks that longer texts fit.
func TestMenuGoldens(t *testing.T) {
	app := core.NewApp()
	if err := input.Install(app); err != nil {
		t.Fatal(err)
	}
	bindings := app.MustResource[*core.ActionMap]()
	for _, lang := range []string{"en", "pt-BR"} {
		c, err := text.Load(loc.Files, lang, false, nil)
		if err != nil {
			t.Fatal(err)
		}
		prefs := settings.Defaults(lang)
		h := newMenus(t)
		fresh := menu.Menu{
			Saved: menu.GoodSave, Monitors: []string{"DP-1", "HDMI-A-1"}, Licences: []string{"library one · MIT", "library two · BSD-3-Clause"},
			Has: menu.Available{Effects: true, Resolution: true, Brightness: true, Fullscreen: true, VSync: true, FrameCap: true},
		}
		m := fresh
		press := func(action string, row int) {
			m.Tick(core.ActionSnapshot{Pressed: bindings.Action(action)}, bindings, &prefs, false, row)
		}
		show := func(name string, screen menu.Screen) {
			t.Helper()
			if m.Screen() != screen {
				t.Fatalf("%s: screen %d, want %d", name, m.Screen(), screen)
			}
			h.Show(m.Panel(c, prefs))
			if h.now == nil {
				t.Fatalf("%s %s is not from a screen file", lang, name)
			}
			for end := time.Now().Add(5 * time.Second); h.now.window.Changed() && time.Now().Before(end); time.Sleep(time.Millisecond) {
				h.now.draw() // an animation
			}
			if size := h.Image().Rect.Size(); size.X > 1280 || size.Y > 720 {
				t.Errorf("%s %s is %v", lang, name, size)
			}
			sameImage(t, lang+"-"+name, h.Image())
		}
		row := func(key string) {
			t.Helper()
			p := m.Panel(c, prefs)
			for i, item := range p.Items[:p.Count] {
				if item.Key == key {
					press("menu.click", i)
					return
				}
			}
			t.Fatalf("no row %s on screen %d", key, m.Screen())
		}
		back := func() { press("resume", -1) }
		show("main", menu.Main)
		row("menu.new")
		show("confirm", menu.Confirm)
		m = fresh
		row("menu.credits")
		show("credits", menu.Credits)
		back()
		row("menu.settings")
		show("settings", menu.Settings)
		for _, page := range []struct {
			key    string
			screen menu.Screen
		}{
			{"settings.audio", menu.Audio}, {"settings.video", menu.Video}, {"settings.display", menu.Display},
			{"settings.controls", menu.Controls}, {"settings.language", menu.Language}, {"settings.access", menu.Access}, {"settings.graphics", menu.Graphics},
		} {
			row(page.key)
			show(page.key[len("settings."):], page.screen)
			if page.screen == menu.Controls {
				row("controls.keys")
				show("keys", menu.Keys)
				row("bind.interact")
				show("rebind", menu.Rebind)
				m = fresh
				row("menu.settings")
				continue
			}
			back()
		}
		back()
		m.ShowPlay()
		m.ShowDialogue(session.TenderGreeting)
		show("dialogue", menu.Dialogue)
		m.ShowLoadError()
		show("load-error", menu.LoadError)
		m = fresh
		m.Warn("software", "llvmpipe")
		press("", -1)
		show("notice", menu.Notice)
	}
}

// TestSubtitleGoldens draws the greeting at each size of the setting, with
// and without the background.
func TestSubtitleGoldens(t *testing.T) {
	for _, lang := range []string{"en", "pt-BR"} {
		c, err := text.Load(loc.Files, lang, false, nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, percent := range []int{100, 150, 200} {
			for _, background := range []bool{true, false} {
				img := subtitleLine(c.Format("dialogue.greeting", 0, nil), 17*float32(percent)/100, background)
				if img.Rect.Dx() > 1280 {
					t.Errorf("%s at %d%% is %v", lang, percent, img.Rect)
				}
				name := fmt.Sprintf("%s-subtitle-%d", lang, percent)
				if !background {
					name += "-outline"
				}
				sameImage(t, name, img)
			}
		}
	}
}

// testDialogues are lines no shipped language has: they check scripts the
// text engine supports, and are not translations to review. The bar marks
// where the box must start its second line.
var testDialogues = []struct{ lang, title, first, second string }{
	{"ar", "مشغّل المضخات", "انتبه لخطواتك حول المضخات، ثم", "أحضر لي هذه العيّنة من المستودع."},
	{"ja", "ポンプ係", "ポンプのまわりでは足もとに気をつけて、倉", "庫からこの水の見本をもってきてください。"},
}

// TestDialogueLineBreaks: the box breaks a long Arabic line at a space and
// a Japanese one, which has none, where its rules allow it. The result must
// be the image of the same text broken by hand. Japanese glyphs come from a
// system font, so only the Arabic box has a reference image.
func TestDialogueLineBreaks(t *testing.T) {
	if _, ok := any(new(shape.Shaper)).(interface{ LineBreaks(string) []int }); !ok {
		t.Skip("the pinned text module has no line breaks")
	}
	for _, tc := range testDialogues {
		t.Run(tc.lang, func(t *testing.T) {
			if tc.lang == "ja" && missingGlyphs(tc.first+tc.second) {
				t.Skip("no Japanese font installed (set TROGON_CJK_FONT)")
			}
			box := func(line string) *image.RGBA {
				h := newPanelHost()
				p := contract.Panel{Title: tc.title}
				p.Add(contract.Item{Kind: contract.RichText, Text: line})
				p.Add(contract.Item{Kind: contract.Button, Text: "OK"})
				h.Show(p)
				return h.Image()
			}
			separator := " "
			if tc.lang == "ja" {
				separator = ""
			}
			got, want := box(tc.first+separator+tc.second), box(tc.first+"\n"+tc.second)
			if dir := os.Getenv("GOD3_GOLDEN_OUT"); dir != "" {
				f, err := os.Create(filepath.Join(dir, "dialogue-"+tc.lang+".png"))
				if err != nil {
					t.Fatal(err)
				}
				defer f.Close()
				if err := png.Encode(f, got); err != nil {
					t.Fatal(err)
				}
			}
			if got.Rect != want.Rect || string(got.Pix) != string(want.Pix) {
				t.Errorf("broken elsewhere: %v, by hand %v", got.Rect, want.Rect)
			}
			if tc.lang == "ar" {
				sameImage(t, "ar-dialogue", got)
			}
		})
	}
}

// missingGlyphs reports text the installed fonts cannot draw: every such
// character looks alike.
func missingGlyphs(s string) bool {
	draw := func(r rune) string {
		l := shape.Layout(string(r), 32, false)
		return string(l.Render(40, 48, 0, 36, image.Black.C).Pix)
	}
	missing := draw('\U0010FFFD')
	for _, r := range s {
		if draw(r) == missing {
			return true
		}
	}
	return false
}
