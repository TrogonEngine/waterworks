package main

import (
	"embed"
	"image"
	"io/fs"
	"strconv"
	"time"

	"github.com/gogpu/ui/event"
	"github.com/gogpu/ui/geometry"
	"github.com/gogpu/ui/offscreen"
	"github.com/gogpu/ui/screen"
	"github.com/gogpu/ui/state"
	"github.com/gogpu/ui/theme/material3"
	"github.com/gogpu/ui/widget"
	viewui "github.com/trogonengine/core/contracts/ui"
)

// The menus are screens/menu.screen. With -screens, a development build reads
// the folder instead and shows what is saved.
//
//go:embed screens
var screenFiles embed.FS

// menuWidth and menuHeight are the most that the window shows at 1280 × 720
// without making a panel smaller.
const menuWidth, menuHeight = 1200, 676

// menuHost draws menus from a screen file, and everything else, such as the
// keeper's log and dialogue, with another host. The menu's own state decides
// what is chosen, so the widgets get no keys and no clicks.
type menuHost struct {
	viewui.PanelHost
	menu   bool // whether the menu is what shows
	packet viewui.Packet
	last   viewui.Panel

	screen *screen.Screen
	window *offscreen.Window
	images [2]*image.RGBA // the renderer uploads an image it has not seen

	title, subtitle state.Signal[string]
	described       state.Signal[bool]
	items           state.Signal[screen.Items]
	rows            []menuRow
	x, y            float32
}

// menuRow has what can change in a row without a new one.
type menuRow struct {
	kind                            viewui.Kind
	text, percent                   state.Signal[string]
	part                            state.Signal[float64]
	on, button, idle, field, chosen state.Signal[bool]
}

// newMenuHost draws the menus of a folder. With every, it looks for changes
// of the file that often.
func newMenuHost(others viewui.PanelHost, files fs.FS, every time.Duration) (*menuHost, error) {
	h := &menuHost{
		PanelHost: others, title: state.NewSignal(""), subtitle: state.NewSignal(""),
		described: state.NewSignal(false), items: state.NewSignal(screen.Items{}),
	}
	look := material3.NewDark(widget.Hex(0xf3be68))
	c := &look.Colors
	c.Primary, c.OnPrimary = widget.Hex(0xf3be68), widget.Hex(0x102f31)
	c.Surface, c.OnSurface = widget.Hex(0x102f31), widget.Hex(0xfff5dd)
	c.SurfaceVariant, c.OnSurfaceVariant = widget.Hex(0x3f706d), widget.Hex(0xfff5dd)
	c.SecondaryContainer, c.OnSecondaryContainer = widget.Hex(0x1f4949), widget.Hex(0xfff5dd)
	h.screen = screen.Open("menu.screen", screen.Options{
		Files: files, Look: screen.MaterialLook(look),
		Data: screen.Data{Values: map[string]any{
			"menu.title": h.title, "menu.subtitle": h.subtitle, "menu.described": h.described, "menu.rows": h.items,
		}},
	})
	if err := h.screen.Err(); err != nil {
		return nil, err
	}
	h.window = offscreen.NewWindow(h.screen.Watch(every))
	h.window.Resize(menuWidth, menuHeight, 1)
	return h, nil
}

// menuFiles returns the menus that are part of the program.
func menuFiles() fs.FS {
	files, err := fs.Sub(screenFiles, "screens")
	if err != nil {
		panic(err)
	}
	return files
}

// Close stops the search for changes.
func (h *menuHost) Close() { h.window.Close() }

func (h *menuHost) Image() *image.RGBA {
	if h.menu {
		return h.images[0]
	}
	return h.PanelHost.Image()
}

func (h *menuHost) ShowPacket(p *viewui.Packet) {
	if h.menu && h.packet == *p {
		h.draw() // an animation, or a saved screen file
		return
	}
	panel := p.Panel()
	if !isMenu(panel) {
		h.menu = false
		h.PanelHost.ShowPacket(p)
		return
	}
	h.Show(panel)
	h.packet = *p
}

func (h *menuHost) Show(p viewui.Panel) {
	h.packet = viewui.Packet{}
	if h.menu = isMenu(p); !h.menu {
		h.PanelHost.Show(p)
		return
	}
	if p != h.last {
		h.last = p
		h.set(p)
	}
	h.draw()
}

// isMenu reports whether every row is something to choose, or progress.
func isMenu(p viewui.Panel) bool {
	for _, item := range p.Items[:p.Count] {
		if item.Kind == viewui.Label || item.Kind == viewui.RichText {
			return false
		}
	}
	return p.Count > 0 && p.Document.Total == 0
}

func (h *menuHost) set(p viewui.Panel) {
	h.title.Set(p.Title)
	h.subtitle.Set(p.Subtitle)
	h.described.Set(p.Subtitle != "")
	same := len(h.rows) == p.Count
	for i := range min(len(h.rows), p.Count) {
		same = same && h.rows[i].kind == p.Items[i].Kind
	}
	if !same {
		h.rows = make([]menuRow, p.Count)
		items := make(screen.Items, p.Count)
		for i := range h.rows {
			h.rows[i], items[i] = newMenuRow(p.Items[i].Kind)
		}
		defer h.items.Set(items)
	}
	for i := range h.rows {
		h.rows[i].set(p.Items[i], i == p.Focus)
	}
}

func newMenuRow(kind viewui.Kind) (menuRow, map[string]any) {
	no := func() state.Signal[bool] { return state.NewSignal(false) }
	r := menuRow{
		kind: kind, text: state.NewSignal(""), percent: state.NewSignal(""), part: state.NewSignal(0.0),
		on: no(), button: no(), idle: no(), field: no(), chosen: no(),
	}
	return r, map[string]any{
		"text": r.text, "percent": r.percent, "part": r.part, "on": r.on,
		"button": r.button, "idleButton": r.idle, "field": r.field, "chosenField": r.chosen,
		"toggle": kind == viewui.Toggle, "slider": kind == viewui.Slider, "progress": kind == viewui.Progress,
	}
}

func (r *menuRow) set(item viewui.Item, chosen bool) {
	button := item.Kind == viewui.Button
	field := item.Kind == viewui.Toggle || item.Kind == viewui.Slider
	part := float64(item.Value)
	if item.Key == "video.scale" {
		part = (part - 1) / .5 // it goes from 100% to 150%
	}
	r.text.Set(item.Text)
	r.percent.Set(strconv.Itoa(int(item.Value*100+.5)) + "%")
	r.part.Set(min(1, max(0, part)))
	r.on.Set(item.Value != 0)
	r.button.Set(button && chosen)
	r.idle.Set(button && !chosen)
	r.field.Set(field)
	r.chosen.Set(field && chosen)
}

// draw makes a new picture if something has changed.
func (h *menuHost) draw() {
	if !h.window.Changed() {
		return
	}
	img, changed := h.window.Draw()
	if !changed {
		return
	}
	h.images[0], h.images[1] = h.images[1], h.images[0]
	if h.images[0] == nil {
		h.images[0] = image.NewRGBA(img.Rect)
	}
	copy(h.images[0].Pix, img.Pix)
}

// Hit returns the row at a point, which also lights up what is there.
func (h *menuHost) Hit(x, y float32) int {
	if !h.menu {
		return h.PanelHost.Hit(x, y)
	}
	at := geometry.Pt(x, y)
	if x != h.x || y != h.y {
		h.x, h.y = x, y
		h.window.HandleEvent(event.NewMouseEvent(event.MouseMove, event.ButtonNone, 0, at, at, event.ModNone))
	}
	rows := h.screen.Widget("rows")
	if rows == nil {
		return -1
	}
	for i, row := range rows.Children() {
		if w, ok := row.(interface{ ScreenBounds() geometry.Rect }); ok && w.ScreenBounds().Contains(at) && h.last.Action(i) != "" {
			return i
		}
	}
	return -1
}
