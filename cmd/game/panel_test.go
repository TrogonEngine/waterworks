package main

import (
	"bytes"
	"fmt"
	"runtime"
	"testing"

	"github.com/trogonengine/core"
	viewui "github.com/trogonengine/core/contracts/ui"
	"github.com/trogonengine/editor/ui"
	"github.com/trogonengine/text"
	"github.com/trogonengine/waterworks/assets/loc"
	"github.com/trogonengine/waterworks/game/input"
	"github.com/trogonengine/waterworks/game/settings"
	menu "github.com/trogonengine/waterworks/game/ui"
)

func TestMenuSurface(t *testing.T) {
	c, err := text.Load(loc.Files, "pt-BR", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	var m menu.Menu
	var h ui.Host
	p := m.Panel(c, settings.Defaults("pt-BR"))
	h.Show(p)
	first := h.Image()
	if first == nil || first.Bounds().Dx() != 400 {
		t.Fatal("empty image")
	}
	if n := testing.AllocsPerRun(200, func() { h.Show(p) }); n != 0 {
		t.Fatal(n)
	}
	if h.Image() != first {
		t.Fatal("idle redraw")
	}
	p.Focus++
	h.Show(p)
	if h.Image() == first {
		t.Fatal("stale image")
	}
}

// A menu draws its whole panel again when a row changes. These caps are
// what that costs with today's text library, which rasterizes every glyph
// on every draw (U5), and not what it should cost: the proposal is 256 KiB
// a scrolling frame. No menu is open while the game plays, and a frame that
// changes nothing allocates nothing.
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
		var h ui.Host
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

func TestHUDObjectiveBudget(t *testing.T) {
	for _, lang := range []string{"pt-BR", "en"} {
		c, err := text.Load(loc.Files, lang, false, nil)
		if err != nil {
			t.Fatal(err)
		}
		app := core.NewApp()
		if err := input.Install(app); err != nil {
			t.Fatal(err)
		}
		client := client{locale: c, hud: &ui.Prompt{}}
		client.loadHUD(app.MustResource[*core.ActionMap](), nil)
		frames := 0
		allocs := testing.AllocsPerRun(120*len(objectives), func() {
			key := objectives[(frames/120)%len(objectives)]
			client.screen = viewui.Packet{Objective: client.hud.ID(key)}
			if client.hud.Composite(&client.screen) == nil {
				panic("missing prompt")
			}
			frames++
		})
		if allocs != 0 {
			t.Fatal(lang, allocs)
		}
		// Measure changes separately so averaging cannot hide a costly swap.
		i := 0
		allocs = testing.AllocsPerRun(100, func() {
			client.screen = viewui.Packet{Objective: client.hud.Variant(objectives[i%len(objectives)], i%3), Carried: viewui.IconID((i / 3) % 3)}
			if client.hud.Composite(&client.screen) == nil {
				panic("missing prompt")
			}
			i++
		})
		if allocs != 0 {
			t.Fatal(lang, "objective changes", allocs)
		}
		t.Logf("%s, %d prebuilt objectives, %.0f allocations/change", lang, len(objectives), allocs)
	}
}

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
	hud := &ui.Prompt{}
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
		packet := viewui.Packet{Objective: c.hud.Variant(tc.key, int(tc.device))}
		plain := hud.Surface(&packet)
		if plain == nil {
			t.Fatal(tc)
		}
		checkGlyphs(t, plain, plain.Bounds().Inset(12), tc.label, 17, false, 0xfff5dd, 0x102f31)
		var last []byte
		for _, icon := range []viewui.IconID{menu.FuseIcon, menu.SampleIcon} {
			packet.Carried = icon
			got := hud.Surface(&packet)
			if got == nil || got.Bounds() != plain.Bounds() || bytes.Equal(plain.Pix, got.Pix) || bytes.Equal(last, got.Pix) {
				t.Fatal(tc, icon)
			}
			for y := range plain.Rect.Dy() {
				start := y * plain.Stride
				end := start + plain.Stride - 48*4
				if !bytes.Equal(plain.Pix[start:end], got.Pix[start:end]) {
					t.Fatal("icon changed text", tc, icon)
				}
			}
			last = got.Pix
		}
	}
}
