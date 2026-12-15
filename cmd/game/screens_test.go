package main

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/trogonengine/core/contracts/platform"
	viewui "github.com/trogonengine/core/contracts/ui"
	"github.com/trogonengine/waterworks/game/session"
	menu "github.com/trogonengine/waterworks/game/ui"
)

func newMenus(t *testing.T) *menuHost {
	t.Helper()
	h, err := newMenuHost(newPanelHost(), menuFiles(), 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	return h
}

// shoot saves what shows if MENU_SHOTS names a folder.
func shoot(t *testing.T, h viewui.PanelHost, name string) {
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
	if err := png.Encode(f, h.Image()); err != nil {
		t.Fatal(err)
	}
}

// Every menu shows its rows from the screen file, and a point in a row is
// that row for the menu's own state.
func TestMenuScreens(t *testing.T) {
	g := newNullGame(t, "pt-BR")
	h := newMenus(t)
	show := func(name string) {
		t.Helper()
		g.prepareUI()
		h.ShowPacket(&g.screen)
		if h.Image() == nil || !h.menu {
			t.Fatalf("%s does not show", name)
		}
		p := g.screen.Panel()
		rows, next := h.screen.Widget("rows").Children(), 0
		if len(rows) != p.Count {
			t.Fatalf("%s has %d rows, not %d", name, len(rows), p.Count)
		}
		for i := range menuHeight {
			y := float32(i)
			if row := h.Hit(menuWidth/2, y); row == next {
				next++
			} else if row != -1 && row != next-1 {
				t.Fatalf("%s: row %d at %v after row %d", name, row, y, next-1)
			}
		}
		if next != p.Count || h.Hit(5, menuHeight/2) != -1 {
			t.Errorf("%s: %d of %d rows take a click", name, next, p.Count)
		}
		h.Hit(-1, -1)
		h.ShowPacket(&g.screen)
		shoot(t, h, name)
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
	g.key(platform.KeyEscape)
	g.clickRow(0)
	g.key(platform.KeyEscape)
	show("pause")

	// Nothing changes, so nothing is drawn or allocated.
	for end := time.Now().Add(5 * time.Second); h.window.Changed() && time.Now().Before(end); time.Sleep(time.Millisecond) {
		h.ShowPacket(&g.screen)
	}
	same := h.Image()
	if n := testing.AllocsPerRun(100, func() { h.ShowPacket(&g.screen) }); n != 0 || h.Image() != same {
		t.Errorf("a frame without changes allocates %v times", n)
	}
}

// Progress shows here too, and the keeper's log and dialogue still show with
// the other host.
func TestMenuHostShares(t *testing.T) {
	h := newMenus(t)
	g := newNullGame(t, "en")
	h.Show(menu.Loading(g.locale, .4))
	if !h.menu || h.Hit(menuWidth/2, menuHeight/2) != -1 || h.rows[0].part.Get() < .39 {
		t.Error("loading")
	}
	shoot(t, h, "loading")

	g.key(platform.KeyEnter)
	g.walkTo("socket")
	for range 30 {
		g.step()
		if g.menu.Screen() == menu.Dialogue {
			break
		}
	}
	if g.sim.ActiveDialogue() != session.TenderGreeting {
		t.Fatal("no dialogue")
	}
	h.ShowPacket(&g.screen)
	if h.menu || h.Image() == nil || h.Image() != h.PanelHost.Image() {
		t.Error("the dialogue is not from the other host")
	}
	shoot(t, h, "dialogue")
	g.pad(0)
	g.key(platform.KeyEscape)
	h.ShowPacket(&g.screen)
	if !h.menu || h.title.Get() != "Paused" {
		t.Errorf("after the dialogue: %q", h.title.Get())
	}
}

// A saved file shows in the menu that is open, and a mistake keeps it.
func TestMenuReload(t *testing.T) {
	dir := t.TempDir()
	save := func(text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, "menu.screen"), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	const row = `List { id: rows; items: menu.rows; Text { text: item.text } }`
	save(row)
	h, err := newMenuHost(newPanelHost(), os.DirFS(dir), time.Millisecond)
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
	if !wait(func() bool { return h.screen.Err() != nil }) || h.Hit(45, 45) != 0 {
		t.Error("a mistake takes the menu away")
	}
}
