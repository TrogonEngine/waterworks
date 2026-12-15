package main

import (
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/trogonengine/ui/offscreen"
	"github.com/trogonengine/ui/primitives"
	"github.com/trogonengine/ui/widget"

	"github.com/trogonengine/core"
	viewui "github.com/trogonengine/core/contracts/ui"
	"github.com/trogonengine/editor/ui"
	"github.com/trogonengine/text"
	"github.com/trogonengine/waterworks/assets/loc"
	"github.com/trogonengine/waterworks/game/input"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
	menu "github.com/trogonengine/waterworks/game/ui"
)

// Compare the actual menu and HUD textures against the complete glyphs on
// an unconstrained line. A layout estimate cannot catch clipped brackets.
func TestPseudoScreens(t *testing.T) {
	app := core.NewApp()
	if err := input.Install(app); err != nil {
		t.Fatal(err)
	}
	bindings := app.MustResource[*core.ActionMap]()
	for _, lang := range []string{"en", "pt-BR"} {
		t.Run(lang, func(t *testing.T) {
			c, err := text.Load(loc.Files, lang, true, nil)
			if err != nil {
				t.Fatal(err)
			}
			save := func(name string, img *image.RGBA) {
				t.Helper()
				if dir := os.Getenv("GOD3_GOLDEN_OUT"); dir != "" {
					if err := os.MkdirAll(dir, 0755); err != nil {
						t.Fatal(err)
					}
					f, err := os.Create(filepath.Join(dir, "m3-pseudo-"+lang+"-"+name+".png"))
					if err != nil {
						t.Fatal(err)
					}
					defer f.Close()
					if err := png.Encode(f, img); err != nil {
						t.Fatal(err)
					}
				}
			}
			check := func(s string) {
				t.Helper()
				if !strings.HasPrefix(s, "[") || !strings.HasSuffix(s, "~]") || strings.Contains(s, "{") {
					t.Errorf("untranslated or unexpanded %q", s)
				}
			}
			prefs := settings.Defaults(lang)
			prefs.UIScale = 1.5
			var m menu.Menu
			var h ui.Host
			show := func(name string, screen menu.Screen) {
				t.Helper()
				var packet viewui.Packet
				p := m.Panel(c, prefs)
				if m.Screen() != screen || !packet.Pack(p) || packet.Panel() != p {
					t.Fatal(name, "menu packet")
				}
				h.ShowPacket(&packet)
				img := h.Image()
				w := img.Bounds().Dx()
				save(name, img)
				check(p.Title)
				checkGlyphs(t, img, image.Rect(24, 22, w-24, 65), p.Title, 32, true, 0xfff5dd, 0x102f31)
				y := 71
				for i, item := range p.Items[:p.Count] {
					check(item.Text)
					label := item.Text
					if item.Kind == viewui.RichText {
						// Both pseudo locales carry the expansion on the last
						// word. Compare each run with its unclipped glyphs.
						split := strings.LastIndexByte(label, ' ')
						if split < 1 || i != 0 || screen != menu.Dialogue {
							t.Fatalf("unexpected speech %q", label)
						}
						checkSpeech(t, &h, label[:split], label[split+1:])
						y += 54 + 26
						continue
					}
					switch item.Kind {
					case viewui.Slider:
						label += "    " + strconv.Itoa(int(item.Value*100+.5)) + "%"
					case viewui.Toggle:
						if item.Value == 0 {
							label = "[ ]  " + label
						} else {
							label = "[x]  " + label
						}
					}
					fg, bg := 0xfff5dd, 0x1f4949
					hit := i
					if item.Disabled && item.Kind != viewui.Label {
						hit, fg, bg = -1, 0x93aeaa, 0x193f41
					} else if item.Kind == viewui.Label {
						hit, bg = -1, 0x102f31
					} else if i == p.Focus {
						fg, bg = 0x102f31, 0xf3be68
					}
					checkGlyphs(t, img, image.Rect(40, y+4, w-40, y+41), label, 19, false, fg, bg)
					if h.Hit(float32(w-25), float32(y+22)) != hit || h.Hit(float32(w-24), float32(y+22)) != -1 {
						t.Errorf("%s row %d hit region", name, i)
					}
					y += 54
				}
			}
			press := func(action string, row int) {
				m.Tick(core.ActionSnapshot{Pressed: bindings.Action(action)}, bindings, &prefs, false, row)
			}
			for _, progress := range []float32{0, .25, .5, 1} {
				p := menu.Loading(c, progress)
				var packet viewui.Packet
				if !packet.Pack(p) || packet.Panel() != p {
					t.Fatal("loading packet")
				}
				h.ShowPacket(&packet)
				img := h.Image()
				w := img.Bounds().Dx()
				check(p.Title)
				check(p.Subtitle)
				checkGlyphs(t, img, image.Rect(24, 22, w-24, 65), p.Title, 32, true, 0xfff5dd, 0x102f31)
				checkGlyphs(t, img, image.Rect(24, 69, w-24, 97), p.Subtitle, 16, false, 0xf3be68, 0x102f31)
				if progress == .5 {
					save("loading", img)
				}
				if h.Hit(40, 120) != -1 {
					t.Fatal("interactive progress bar")
				}
				for i := 0; i < 4; i++ {
					x := 24 + (w-48)*(2*i+1)/8
					want := color.RGBA{0x1f, 0x49, 0x49, 0xff}
					if float32(i)/4 < progress {
						want = color.RGBA{0xf3, 0xbe, 0x68, 0xff}
					}
					if got := img.RGBAAt(x, 120); got != want {
						t.Errorf("loading %.2f x=%d got %v want %v", progress, x, got, want)
					}
				}
			}
			show("main", menu.Main)
			press("menu.click", 2)
			show("settings", menu.Settings)
			press("menu.click", 0)
			show("audio", menu.Audio)
			press("resume", -1)
			press("menu.click", 1)
			show("video", menu.Video)
			press("resume", -1)
			for row, page := range []menu.Screen{2: menu.Display, 3: menu.Controls, 4: menu.Language, 5: menu.Access} {
				if page == 0 {
					continue
				}
				press("menu.click", row)
				show(fmt.Sprint("page", row), page)
				if page == menu.Controls {
					for i, column := range []menu.Screen{menu.Keys, menu.Pads} {
						press("menu.click", i)
						show(fmt.Sprint("bindings", i), column)
						press("menu.click", 0)
						if m.Screen() != menu.Rebind {
							t.Fatal("rebind")
						}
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
			show("pause", menu.Paused)
			press("resume", -1)
			m.ShowDialogue(session.TenderGreeting)
			show("tender-greeting", menu.Dialogue)
			press("activate", -1)
			m.ShowDialogue(session.TenderCode)
			show("tender-code", menu.Dialogue)
			press("activate", -1)
			m.ReadBook()
			for page := 1; page <= 3; page++ {
				for _, offset := range []int{0, 3} {
					m.ScrollBook(float32(offset))
					p := m.Panel(c, prefs)
					var packet viewui.Packet
					if m.Screen() != menu.Book || p.Document.Offset != offset || !packet.Pack(p) || packet.Panel() != p {
						t.Fatal("book packet")
					}
					h.ShowPacket(&packet)
					img := h.Image()
					save(p.Items[0].Key, img)
					check(p.Title)
					check(p.Subtitle)
					checkGlyphs(t, img, image.Rect(28, 26, 716, 69), p.Title, 32, true, 0xfff5dd, 0x102f31)
					checkGlyphs(t, img, image.Rect(28, 70, 716, 105), p.Subtitle, 16, false, 0xf3be68, 0x102f31)
					for i, item := range p.Items[:p.Count] {
						check(item.Text)
						if i < 3 {
							y := 120 + 40*i
							checkGlyphs(t, img, image.Rect(44, y, 694, y+40), item.Text, 21, offset+i == 0, 0x102f31, 0xfff5dd)
						} else {
							x := 28 + (i-3)*232
							fg, bg := 0xfff5dd, 0x245456
							if item.Disabled {
								fg, bg = 0x93aeaa, 0x193f41
							}
							checkGlyphs(t, img, image.Rect(x+10, 271, x+214, 303), item.Text, 16, false, fg, bg)
						}
					}
				}
				press("menu.right", -1)
			}
			m.ShowLoadError()
			show("load-error", menu.LoadError)
			hud := &ui.Prompt{}
			gameClient := client{locale: c, hud: hud}
			gameClient.loadHUD(bindings, nil)
			var size image.Point
			for device, label := range []string{"E", "M1", "A"} {
				drop := "Q"
				if label == "A" {
					drop = "X"
				}
				for _, key := range objectives {
					msg := c.Format(key, 0, map[string]string{"key": label, "drop": drop})
					check(msg)
					img := hud.Image(hud.Variant(key, device))
					if img == nil {
						t.Fatal("missing HUD", key)
					}
					name := key
					if device != 0 {
						name += "-" + label
					}
					save(name, img)
					if size != (image.Point{}) && size != img.Bounds().Size() {
						t.Fatal("HUD swaps must reuse the same texture")
					}
					size = img.Bounds().Size()
					checkGlyphs(t, img, img.Bounds().Inset(12), msg, 17, false, 0xfff5dd, 0x102f31)
				}
			}
			t.Logf("loading, 6 menu panels, 2 dialogue panels, 6 book positions, %d HUD prompts at %v", 3*len(objectives), size)
		})
	}
}

func checkGlyphs(t *testing.T, img *image.RGBA, box image.Rectangle, s string, size float32, bold bool, fg, bg int) {
	t.Helper()
	label := primitives.Text(s).FontSize(size).Color(widget.Hex(uint32(fg)))
	if bold {
		label.Bold()
	}
	ref := offscreen.NewRenderer(1280, 72, offscreen.WithBackground(widget.Hex(uint32(bg))))
	ref.Render(primitives.HBox(label).PaddingXY(10, 10))
	ink := func(im *image.RGBA, r image.Rectangle) (image.Rectangle, int) {
		base := im.RGBAAt(r.Max.X-1, r.Min.Y)
		var bounds image.Rectangle
		count := 0
		for y := r.Min.Y; y < r.Max.Y; y++ {
			for x := r.Min.X; x < r.Max.X; x++ {
				if im.RGBAAt(x, y) != base {
					bounds = bounds.Union(image.Rect(x, y, x+1, y+1))
					count++
				}
			}
		}
		return bounds, count
	}
	expected, n := ink(ref.Image(), ref.Image().Bounds())
	got, m := ink(img, box)
	if n == 0 || got.Size() != expected.Size() || n != m {
		t.Errorf("%q: %v ink pixels in %v, expected %v in %v", s, m, got, n, expected)
	}
}

func checkSpeech(t *testing.T, h *ui.Host, first, second string) {
	t.Helper()
	img := h.Image()
	w := img.Bounds().Dx()
	checkGlyphs(t, img, image.Rect(40, 78, w-40, 105), first, 21, false, 0xfff5dd, 0x102f31)
	checkGlyphs(t, img, image.Rect(40, 105, w-40, 133), second, 21, false, 0xfff5dd, 0x102f31)
	for y := 72; y < 151; y++ {
		if h.Hit(float32(w/2), float32(y)) != -1 {
			t.Fatalf("interactive speech or gap at y=%d", y)
		}
	}
}

// Check both speech lines against independently rendered text before
// expansion. Moving the button must also move the entire clickable area.
func TestTenderSpeech(t *testing.T) {
	app := core.NewApp()
	if err := input.Install(app); err != nil {
		t.Fatal(err)
	}
	bindings := app.MustResource[*core.ActionMap]()
	for _, tc := range []struct {
		lang        string
		breakBefore [2]string
	}{
		{"en", [2]string{" around", " from"}},
		{"pt-BR", [2]string{" pelas", " do "}},
	} {
		t.Run(tc.lang, func(t *testing.T) {
			c, err := text.Load(loc.Files, tc.lang, false, nil)
			if err != nil {
				t.Fatal(err)
			}
			prefs := settings.Defaults(tc.lang)
			var m menu.Menu
			m.Tick(core.ActionSnapshot{Pressed: bindings.Action("activate")}, bindings, &prefs, false, -1)
			var h ui.Host
			for i, line := range []session.TenderLine{session.TenderGreeting, session.TenderCode} {
				m.ShowDialogue(line)
				p := m.Panel(c, prefs)
				h.Show(p)
				img := h.Image()
				w := img.Bounds().Dx()
				label := p.Items[0].Text
				j := strings.Index(label, tc.breakBefore[i])
				if j < 1 {
					t.Fatalf("unexpected speech %q", label)
				}
				checkSpeech(t, &h, label[:j], label[j+1:])
				if i == 1 {
					checkGlyphs(t, img, image.Rect(40, 155, w-40, 192), p.Items[1].Text, 19, false, 0xfff5dd, 0x102f31)
				}
				y := 151 + 54*i
				checkGlyphs(t, img, image.Rect(40, y+4, w-40, y+41), p.Items[p.Focus].Text, 19, false, 0x102f31, 0xf3be68)
				for dy := -1; dy <= 45; dy++ {
					want := p.Focus
					if dy < 0 || dy >= 45 {
						want = -1
					}
					if got := h.Hit(float32(w/2), float32(y+dy)+.5); got != want {
						t.Fatalf("button y=%d hit %d want %d", y+dy, got, want)
					}
				}
				click := h.Hit(float32(w/2), float32(y+22))
				if m.Tick(core.ActionSnapshot{Pressed: bindings.Action("menu.click")}, bindings, &prefs, false, click).Command != session.Resume {
					t.Fatal("continue")
				}
			}
		})
	}
}
