package main

import (
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/trogonengine/ui/widget"

	"github.com/trogonengine/core"
	"github.com/trogonengine/core/contracts/platform"
	viewui "github.com/trogonengine/core/contracts/ui"
	"github.com/trogonengine/text"
	"github.com/trogonengine/waterworks/assets/loc"
	"github.com/trogonengine/waterworks/game/input"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
	menu "github.com/trogonengine/waterworks/game/ui"
)

func newMenus(t *testing.T) *screenHost {
	t.Helper()
	h, err := newScreenHost(newPanelHost(), ownScreens(), 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	return h
}

// shoot saves what shows if MENU_SHOTS names a folder.
func shoot(t *testing.T, img image.Image, name string) {
	t.Helper()
	dir := os.Getenv("MENU_SHOTS")
	if dir == "" {
		return
	}
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

// Every menu shows its rows from the screen file, and a point in a row is
// that row for the menu's own state. Disabled rows and lines to read take
// none.
func TestMenuScreens(t *testing.T) {
	g := newNullGame(t, "pt-BR")
	h := newMenus(t)
	show := func(name string) {
		t.Helper()
		g.prepareUI()
		h.ShowPacket(&g.screen)
		if h.Image() == nil || h.now != &h.menu {
			t.Fatalf("%s does not show", name)
		}
		p := g.screen.Panel()
		rows := h.menu.screen.Widget("rows").Children()
		var want []int
		for i := range p.Count {
			if p.Action(i) != "" {
				want = append(want, i)
			}
		}
		if len(rows) != p.Count {
			t.Fatalf("%s has %d rows, not %d", name, len(rows), p.Count)
		}
		if got := rowsAt(h, screenWidth/2, true); !slices.Equal(got, want) || h.Hit(5, screenHeight/2) != -1 {
			t.Errorf("%s: rows %v take a click, not %v", name, got, want)
		}
		h.Hit(-1, -1)
		h.ShowPacket(&g.screen)
		shoot(t, h.Image(), name)
	}
	g.step()
	show("main")
	before := h.Image()
	g.key(platform.KeyDown)
	h.ShowPacket(&g.screen)
	if h.Image() == before {
		t.Error("the renderer would not see that the focus moved")
	}
	show("main-settings")
	g.key(platform.KeyEnter)
	show("settings")
	g.key(platform.KeyEnter)
	g.key(platform.KeyLeft)
	show("audio")
	if h.rows[0].percent.Get() != "95%" {
		t.Errorf("volume is %s", h.rows[0].percent.Get())
	}
	g.key(platform.KeyEscape)
	g.clickRow(1)
	show("video")
	g.key(platform.KeyEscape)
	g.row("settings.controls")
	show("controls")
	g.row("controls.keys")
	show("keys")
	g.row("bind.interact")
	show("rebind")
	g.key(platform.KeyEscape)
	g.key(platform.KeyEscape)
	g.key(platform.KeyEscape)
	g.row("settings.display")
	show("display")
	g.key(platform.KeyEscape)
	g.key(platform.KeyEscape)
	g.row("menu.credits")
	show("credits")
	g.key(platform.KeyEscape)
	g.clickRow(0)
	g.key(platform.KeyEscape)
	show("pause")

	// Nothing changes, so nothing is drawn or allocated.
	for end := time.Now().Add(5 * time.Second); h.menu.window.Changed() && time.Now().Before(end); time.Sleep(time.Millisecond) {
		h.ShowPacket(&g.screen)
	}
	same := h.Image()
	if n := testing.AllocsPerRun(100, func() { h.ShowPacket(&g.screen) }); n != 0 || h.Image() != same {
		t.Errorf("a frame without changes allocates %v times", n)
	}
}

// Progress shows as a menu without anything to click.
func TestLoadingScreen(t *testing.T) {
	h := newMenus(t)
	g := newNullGame(t, "en")
	h.Show(menu.Loading(g.locale, .4))
	if h.now != &h.menu || h.Hit(screenWidth/2, screenHeight/2) != -1 || h.rows[0].part.Get() < .39 {
		t.Error("loading")
	}
	shoot(t, h.Image(), "loading")
}

// rowsAt returns every row that a click reaches on a line across the canvas
// or, with down, from its top to its bottom.
func rowsAt(h *screenHost, at float32, down bool) []int {
	var rows []int
	n := screenWidth
	if down {
		n = screenHeight
	}
	for i := range n {
		x, y := float32(i), at
		if down {
			x, y = at, float32(i)
		}
		if row := h.Hit(x, y); row != -1 && !slices.Contains(rows, row) {
			rows = append(rows, row)
		}
	}
	h.Hit(-1, -1)
	return rows
}

// longText returns a language with the pseudo-locale's longer text, and the
// game's actions.
func longText(t *testing.T, lang string) (*text.Catalog, *core.ActionMap) {
	t.Helper()
	cat, err := text.Load(loc.Files, lang, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	app := core.NewApp()
	if err := input.Install(app); err != nil {
		t.Fatal(err)
	}
	return cat, app.MustResource[*core.ActionMap]()
}

// Speech wraps, the code has its own line, and only the button takes a click.
func TestDialogueScreen(t *testing.T) {
	for _, lang := range []string{"en", "pt-BR"} {
		h := newMenus(t)
		cat, bindings := longText(t, lang)
		prefs := settings.Defaults(lang)
		for _, line := range []session.TenderLine{session.TenderGreeting, session.TenderCode} {
			var m menu.Menu
			m.Tick(core.ActionSnapshot{Pressed: bindings.Action("activate")}, bindings, &prefs, false, -1)
			m.ShowDialogue(line)
			p := m.Panel(cat, prefs)
			h.Show(p)
			if h.now != &h.dialogue || h.Image() == nil {
				t.Fatalf("line %d is not from the screen file", line)
			}
			if got := rowsAt(h, screenWidth/2, true); !slices.Equal(got, []int{p.Count - 1}) {
				t.Errorf("a click reaches rows %v, not the button", got)
			}
			if problems := widget.LayoutProblems(h.dialogue.screen); len(problems) > 0 {
				t.Errorf("%s: %v", lang, problems)
			}
			h.Show(p)
			shoot(t, h.Image(), fmt.Sprintf("dialogue-%s-%d", lang, line))
		}
	}
}

// Each page of the log shows its lines, its place, and the buttons that work.
func TestBookScreen(t *testing.T) {
	for _, lang := range []string{"en", "pt-BR"} {
		h := newMenus(t)
		cat, bindings := longText(t, lang)
		prefs := settings.Defaults(lang)
		var m menu.Menu
		m.Tick(core.ActionSnapshot{Pressed: bindings.Action("activate")}, bindings, &prefs, false, -1)
		m.ReadBook()
		for page, want := range [][]int{{4, 5}, {3, 4, 5}, {3, 5}} {
			for _, offset := range []float32{0, 3} {
				m.ScrollBook(offset)
				p := m.Panel(cat, prefs)
				h.Show(p)
				if h.now != &h.book || h.Image() == nil {
					t.Fatalf("page %d is not from the screen file", page+1)
				}
				if got := rowsAt(h, 478-22, false); !slices.Equal(got, want) {
					t.Errorf("page %d: a click reaches rows %v, not %v", page+1, got, want)
				}
				if problems := widget.LayoutProblems(h.book.screen); len(problems) > 0 {
					t.Errorf("%s page %d: %v", lang, page+1, problems)
				}
				h.Show(p)
				// The thumb of the track is at the top, then at the bottom.
				top, bottom := h.Image().RGBAAt(228+713, 169+130), h.Image().RGBAAt(228+713, 169+230)
				if (top.R > bottom.R) != (offset == 0) {
					t.Errorf("offset %v: the track is %v, then %v", offset, top, bottom)
				}
				shoot(t, h.Image(), fmt.Sprintf("book-%s-%d-%v", lang, page+1, offset))
			}
			m.Tick(core.ActionSnapshot{Pressed: bindings.Action("menu.right")}, bindings, &prefs, false, -1)
		}
	}
}

// Text that has to be shaped still shows, with the other host.
func TestShapedText(t *testing.T) {
	h := newMenus(t)
	p := viewui.Panel{Title: "\u0627\u0628\u062f\u0623"}
	p.Add(viewui.Item{Key: "a", Kind: viewui.Button, Text: "A"})
	h.Show(p)
	if h.now != nil || h.Image() == nil || h.Image() != h.PanelHost.Image() {
		t.Error("Arabic is not from the host that shapes it")
	}
	p.Title = "A"
	h.Show(p)
	if h.now != &h.menu || h.Image() == h.PanelHost.Image() {
		t.Error("the menu does not come back")
	}
}

// A saved file shows in the menu that is open, and a mistake keeps it.
func TestMenuReload(t *testing.T) {
	dir := t.TempDir()
	if err := os.CopyFS(dir, ownScreens()); err != nil {
		t.Fatal(err)
	}
	save := func(text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, "menu.screen"), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	const row = `List { id: rows; items: menu.rows; Text { text: item.text } }`
	save(row)
	h, err := newScreenHost(newPanelHost(), os.DirFS(dir), time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	p := viewui.Panel{Title: "Menu"}
	p.Add(viewui.Item{Key: "a", Kind: viewui.Button, Text: "A"})
	var packet viewui.Packet
	packet.Pack(p)
	h.ShowPacket(&packet)
	first := h.Image()

	wait := func(done func() bool) bool {
		for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(2 * time.Millisecond) {
			h.ShowPacket(&packet)
			if done() {
				return true
			}
		}
		return false
	}
	save("Column { padding: 40; " + row + " }")
	if !wait(func() bool { return h.Image() != first && h.Hit(45, 45) == 0 }) {
		t.Error("the saved file does not show")
	}
	save("Column {")
	if !wait(func() bool { return h.menu.screen.Err() != nil }) || h.Hit(45, 45) != 0 {
		t.Error("a mistake takes the menu away")
	}
}

// A click finds the same row in a window of any size.
func TestHitScales(t *testing.T) {
	h := newMenus(t)
	p := viewui.Panel{Title: "Menu"}
	for _, key := range []string{"a", "b", "c"} {
		p.Add(viewui.Item{Key: key, Kind: viewui.Button, Text: key})
	}
	for _, w := range windows {
		h.Resize(w.width, w.height, w.scale)
		h.Show(p)
		size := h.Image().Rect.Size()
		next := 0
		for y := range size.Y {
			if row := h.Hit(float32(size.X)/2, float32(y)); row == next {
				next++
			}
		}
		if next != p.Count || h.Hit(5, float32(size.Y)/2) != -1 {
			t.Errorf("%v: %d of %d rows take a click", w, next, p.Count)
		}
	}
}
