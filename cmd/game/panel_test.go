package main

import (
	"bytes"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/trogonengine/ui/widget"

	"github.com/trogonengine/core"
	viewui "github.com/trogonengine/core/contracts/ui"
	"github.com/trogonengine/text"
	"github.com/trogonengine/waterworks/assets/loc"
	"github.com/trogonengine/waterworks/game/input"
	"github.com/trogonengine/waterworks/game/settings"
	menu "github.com/trogonengine/waterworks/game/ui"
)

func newHUD(t testing.TB) *hudScreen {
	t.Helper()
	h, err := newHUDScreen(ownScreens(), 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	return h
}

// A menu draws its whole panel again when a row changes. These caps are
// what that cost when the toolkit's host drew the menus, and not what it
// should cost: the proposal is 256 KiB a scrolling frame. No menu is open
// while the game plays, and a frame that changes nothing allocates nothing.
const (
	capMenuRowBytes = 4 << 20
	capScrollBytes  = 18 << 20
)

func TestMenuRedrawCaps(t *testing.T) {
	c, err := text.Load(loc.Files, "en", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	row := func(i int) viewui.Panel {
		p := new(menu.Menu).Panel(c, settings.Defaults("en"))
		p.Focus = i % 3
		return p
	}
	credits := func(i int) viewui.Panel {
		p := viewui.Panel{Title: "Credits", Focus: 12}
		for n := range 12 {
			p.Add(viewui.Item{Kind: viewui.Label, Text: fmt.Sprintf("Line %d of the licences of this game", i+n), Disabled: true})
		}
		return p
	}
	for _, tc := range []struct {
		name  string
		limit uint64
		panel func(int) viewui.Panel
	}{{"menu row", capMenuRowBytes, row}, {"credits scroll", capScrollBytes, credits}} {
		h := newMenus(t)
		h.Show(tc.panel(0)) // loads the fonts
		const frames = 30
		panels := make([]viewui.Panel, frames)
		for i := range panels {
			panels[i] = tc.panel(i + 1)
		}
		var a, b runtime.MemStats
		runtime.ReadMemStats(&a)
		for _, p := range panels {
			h.Show(p)
		}
		runtime.ReadMemStats(&b)
		n := (b.TotalAlloc - a.TotalAlloc) / frames
		t.Logf("%s: %d KiB and %d allocations a redraw of %v", tc.name, n>>10, (b.Mallocs-a.Mallocs)/frames, h.Image().Bounds().Size())
		if n > tc.limit {
			t.Errorf("%s allocates %d bytes a redraw, cap %d", tc.name, n, tc.limit)
		}
	}
}

// A frame without changes costs nothing, and neither does text that comes
// back. A change draws a new picture and leaves the last one alone.
func TestHUDBudget(t *testing.T) {
	for _, lang := range []string{"pt-BR", "en"} {
		cat, err := text.Load(loc.Files, lang, false, nil)
		if err != nil {
			t.Fatal(err)
		}
		app := core.NewApp()
		if err := input.Install(app); err != nil {
			t.Fatal(err)
		}
		hud := newHUD(t)
		c := client{locale: cat, hud: hud}
		c.loadHUD(app.MustResource[*core.ActionMap](), nil)
		first := viewui.Packet{Objective: hud.ID("hud.breaker")}
		second := viewui.Packet{Objective: hud.ID("hud.socket"), Prompt: hud.ID("hud.insert"), Carried: menu.FuseIcon}
		a := hud.Composite(&first)
		before := bytes.Clone(a.Pix)
		b := hud.Composite(&second)
		if a == b || bytes.Equal(a.Pix, b.Pix) || !bytes.Equal(a.Pix, before) || a.Rect != b.Rect {
			t.Fatal("a change does not draw a new picture of the same size")
		}
		for fade := range 12 {
			first.Fade = uint8(fade)
			if hud.Composite(&first) != a {
				t.Fatal("a fade draws again")
			}
		}
		if n := testing.AllocsPerRun(100, func() { hud.Composite(&first); hud.Composite(&second) }); n != 0 {
			t.Errorf("text that comes back allocates %v times", n)
		}
		// What it keeps has a limit.
		for i := range objectives {
			hud.Composite(&viewui.Packet{Objective: hud.ID(objectives[i]), Caption: 1})
			if len(hud.drawn) > hudPictures {
				t.Fatalf("it keeps %d pictures", len(hud.drawn))
			}
		}
		shoot(t, hud.Composite(&viewui.Packet{
			Objective: hud.ID("hud.socket"), Prompt: hud.ID("hud.insert"), Subtitle: hud.ID("dialogue.greeting"),
			Caption: hud.ID("hud.fuseTaken"), Carried: menu.FuseIcon,
		}), "hud-"+lang)

		// A window of another size has a sharp picture with the same parts.
		for _, w := range windows {
			hud.Resize(w.width, w.height, w.scale)
			img := hud.Composite(&second)
			margin := int(34 * (min(w.scale, sharpest) - 1))
			if x := float32(img.Rect.Dx()) * hud.PictureScale(); x > .94*float32(w.width) || x < min(990*w.scale, .92*float32(w.width)) {
				t.Errorf("in %v the HUD is %v wide", w, x)
			}
			if bottom := img.Rect.Dy() - margin; img.RGBAAt(img.Rect.Dx()/2, bottom-4).A == 0 || img.RGBAAt(img.Rect.Dx()/2, bottom+4).A != 0 && margin > 8 {
				t.Errorf("in %v the HUD does not end %d pixels above the edge", w, margin)
			}
			if problems := widget.LayoutProblems(hud.page.screen); len(problems) > 0 {
				t.Errorf("in %v: %v", w, problems)
			}
			if hud.Composite(&second) != img {
				t.Error("the same size draws again")
			}
			shoot(t, img, fmt.Sprintf("hud-%s-%dx%d@%v", lang, w.width, w.height, w.scale))
		}
	}
}

// The HUD names the key that is bound, for each device, and shows what is
// carried next to the objective.
func TestHUDCarryAndRebind(t *testing.T) {
	m, err := core.ParseActionMap([]byte(`{"contexts":[{"name":"play","enabled":true,"bindings":[
 {"device":"keyboard","code":9,"action":"interact"},
 {"device":"gamepad","code":2,"action":"interact"},
 {"device":"keyboard","code":10,"action":"drop"}
 ]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	cat, err := text.Load(loc.Files, "en", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	hud := newHUD(t)
	c := client{locale: cat, hud: hud}
	c.loadHUD(m, nil)
	for _, tc := range []struct {
		key    string
		device core.InputDevice
		label  string
	}{
		{"hud.insert", core.DeviceKeyboard, "[F] Insert the fuse"},
		{"hud.insert", core.DeviceGamepad, "[X] Insert the fuse"},
		{"hud.socket", core.DeviceGamepad, "Carry the fuse to the centre pump · G to drop"},
	} {
		id := hud.Variant(tc.key, int(tc.device))
		if got := hud.texts[id]; got != tc.label {
			t.Errorf("%s is %q, not %q", tc.key, got, tc.label)
		}
		seen := []*image.RGBA{hud.Composite(&viewui.Packet{Objective: id})}
		for _, icon := range []viewui.IconID{menu.FuseIcon, menu.SampleIcon} {
			img := hud.Composite(&viewui.Packet{Objective: id, Carried: icon})
			for _, other := range seen {
				if bytes.Equal(img.Pix, other.Pix) {
					t.Errorf("%s: icon %d does not show", tc.key, icon)
				}
			}
			seen = append(seen, img)
		}
	}
	if hud.Variant("hud.insert", 9) != 0 || hud.ID("none") != 0 {
		t.Error("an unknown text has an id")
	}
	if hud.Composite(&viewui.Packet{}) != nil || hud.Composite(nil) != nil {
		t.Error("an empty HUD has a picture")
	}
}

// A saved file changes the HUD that shows.
func TestHUDReload(t *testing.T) {
	dir := t.TempDir()
	if err := os.CopyFS(dir, ownScreens()); err != nil {
		t.Fatal(err)
	}
	hud, err := newHUDScreen(os.DirFS(dir), time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	defer hud.Close()
	hud.Load([]string{"a"}, func(string, int, map[string]string) string { return "Text" }, nil)
	p := viewui.Packet{Objective: hud.ID("a")}
	before := hud.Composite(&p)
	if err := os.WriteFile(filepath.Join(dir, "hud.screen"), []byte(`Stack { HudLine { text: hud.objective } }`), 0o600); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(2 * time.Millisecond) {
		if img := hud.Composite(&p); !bytes.Equal(img.Pix, before.Pix) {
			break
		}
		if time.Now().After(end) {
			t.Fatal("the saved file does not show")
		}
	}
}
