package main

import (
	"embed"
	"image"
	"io/fs"
	"strconv"
	"time"

	viewui "github.com/trogonengine/core/contracts/ui"
	"github.com/trogonengine/text/shape"
	"github.com/trogonengine/ui/event"
	"github.com/trogonengine/ui/geometry"
	"github.com/trogonengine/ui/offscreen"
	"github.com/trogonengine/ui/screen"
	"github.com/trogonengine/ui/state"
	"github.com/trogonengine/ui/widget"
	"github.com/trogonengine/waterworks/cmd/internal/gamelook"
)

// The menus, the dialogue and the keeper's log are the files in screens. With
// -screens, a development build reads that folder instead and shows what is
// saved.
//
//go:embed screens
var screenFiles embed.FS

// screenWidth and screenHeight are the points that a panel has in a window of
// 1280 × 720, which is as much as the canvas shows without making it smaller.
const screenWidth, screenHeight = 1200, 676

// sharpest is the most pixels that are drawn for a point, as pictures are made
// on the CPU while the game waits. At 3840 × 2160 a point has 3, and the canvas
// makes up for the rest: a change of a menu takes 23 ms instead of 52, and one
// of the HUD 4 ms instead of 9.
const sharpest = 2

// page is a screen file and the picture of it.
type page struct {
	screen  *screen.Screen
	window  *offscreen.Window
	images  [2]*image.RGBA // the renderer uploads an image it has not seen
	values  map[string]any
	buttons []string // ids of the last rows of the panel
}

// put changes a value of the file, or adds it before the file is open.
func put[T any](p *page, name string, v T) {
	if s, ok := p.values[name].(state.Signal[T]); ok {
		s.Set(v)
		return
	}
	p.values[name] = state.NewSignal(v)
}

// open reads the file, whose values must all be there. With every, it looks
// for changes that often.
func (p *page) open(name string, files fs.FS, every time.Duration) error {
	p.screen = screen.Open(name, screen.Options{
		Files: files, Look: gamelook.New(), Data: screen.Data{Values: p.values},
	})
	if err := p.screen.Err(); err != nil {
		return err
	}
	p.window = offscreen.NewWindow(p.screen.Watch(every))
	p.window.Resize(screenWidth, screenHeight, 1)
	return nil
}

// draw makes a new picture if something has changed.
func (p *page) draw() {
	if !p.window.Changed() {
		return
	}
	img, changed := p.window.Draw()
	if !changed {
		return
	}
	p.images[0], p.images[1] = p.images[1], p.images[0]
	if p.images[0] == nil || p.images[0].Rect != img.Rect {
		p.images[0] = image.NewRGBA(img.Rect)
	}
	copy(p.images[0].Pix, img.Pix)
}

func contains(w widget.Widget, at geometry.Point) bool {
	b, ok := w.(interface{ ScreenBounds() geometry.Rect })
	return ok && b.ScreenBounds().Contains(at)
}

// hit returns the row of a panel at a point, or -1.
func (p *page) hit(panel viewui.Panel, at geometry.Point) int {
	for i, id := range p.buttons {
		if contains(p.screen.Widget(id), at) {
			return panel.Count - len(p.buttons) + i
		}
	}
	if rows := p.screen.Widget("rows"); rows != nil {
		for i, row := range rows.Children() {
			if contains(row, at) {
				return i
			}
		}
	}
	return -1
}

// screenHost draws panels from screen files. Text that has to be shaped, such
// as Arabic, goes to another host. The panel's own state decides what is
// chosen, so the widgets get no keys and no clicks.
type screenHost struct {
	viewui.PanelHost
	menu, dialogue, book page
	now                  *page // nil while the other host shows

	packet viewui.Packet
	last   viewui.Panel
	rows   []menuRow
	at     geometry.Point
	scale  float32 // pixels of a point in the window
}

// menuRow has what can change in a row without a new one.
type menuRow struct {
	kind                            viewui.Kind
	text, percent                   state.Signal[string]
	part                            state.Signal[float64]
	on, button, idle, field, chosen state.Signal[bool]
	enabled                         state.Signal[bool]
}

// newScreenHost draws the files of a folder. With every, it looks for changes
// of them that often.
func newScreenHost(others viewui.PanelHost, files fs.FS, every time.Duration) (*screenHost, error) {
	h := &screenHost{PanelHost: others, scale: 1}
	h.dialogue.buttons = []string{"continue"}
	h.book.buttons = []string{"previous", "next", "close"}
	for _, p := range []*page{&h.menu, &h.dialogue, &h.book} {
		p.values = map[string]any{}
	}
	h.setMenu(viewui.Panel{})
	h.setDialogue(viewui.Panel{})
	h.setBook(viewui.Panel{})
	for _, f := range []struct {
		p    *page
		name string
	}{{&h.menu, "menu.screen"}, {&h.dialogue, "dialogue.screen"}, {&h.book, "book.screen"}} {
		if err := f.p.open(f.name, files, every); err != nil {
			h.Close()
			return nil, err
		}
	}
	return h, nil
}

// ownScreens returns the files that are part of the program.
func ownScreens() fs.FS {
	files, err := fs.Sub(screenFiles, "screens")
	if err != nil {
		panic(err)
	}
	return files
}

// Close stops the search for changes.
func (h *screenHost) Close() {
	for _, p := range []*page{&h.menu, &h.dialogue, &h.book} {
		if p.window != nil {
			p.window.Close()
		}
	}
}

// Resize draws for a window of so many pixels, with scale pixels for a point.
func (h *screenHost) Resize(width, height int, scale float32) {
	h.scale = scale
	for _, p := range []*page{&h.menu, &h.dialogue, &h.book} {
		p.window.Resize(int(float32(width)*screenWidth/1280/scale), int(float32(height)*screenHeight/720/scale), float64(min(scale, sharpest)))
	}
}

// PictureScale returns the pixels of the window for one of [screenHost.Image].
func (h *screenHost) PictureScale() float32 {
	if h.now != nil {
		return h.scale / min(h.scale, sharpest)
	}
	return h.scale
}

func (h *screenHost) Image() *image.RGBA {
	if h.now != nil {
		return h.now.images[0]
	}
	return h.PanelHost.Image()
}

func (h *screenHost) ShowPacket(p *viewui.Packet) {
	switch {
	case h.packet != *p || h.now == nil:
		h.Show(p.Panel())
		h.packet = *p
	default:
		h.now.draw() // an animation, or a saved screen file
	}
}

func (h *screenHost) Show(p viewui.Panel) {
	h.packet = viewui.Packet{}
	h.now = h.pageFor(p)
	if h.now == nil {
		h.PanelHost.Show(p)
		return
	}
	if p != h.last {
		h.last = p
		switch h.now {
		case &h.menu:
			h.setMenu(p)
		case &h.dialogue:
			h.setDialogue(p)
		case &h.book:
			h.setBook(p)
		}
	}
	h.now.draw()
}

// pageFor returns the file for a panel: the book has a document, dialogue
// starts with speech, and every row of a menu is something to choose, progress
// or a line to read.
func (h *screenHost) pageFor(p viewui.Panel) *page {
	if p.Count == 0 || shape.NeedsShaping(p.Title) || shape.NeedsShaping(p.Subtitle) {
		return nil
	}
	labels, speech := 0, 0
	for _, item := range p.Items[:p.Count] {
		if shape.NeedsShaping(item.Text) {
			return nil
		}
		if item.Kind == viewui.Label || item.Kind == viewui.RichText {
			labels++
		}
		if item.Kind == viewui.RichText {
			speech++
		}
	}
	switch {
	case p.Document.Total > 0:
		if labels == p.Document.Visible && p.Count == labels+len(h.book.buttons) {
			return &h.book
		}
	case p.Items[0].Kind == viewui.RichText:
		if labels == p.Count-1 && labels <= 2 {
			return &h.dialogue
		}
	case speech == 0:
		return &h.menu
	}
	return nil
}

func (h *screenHost) setDialogue(p viewui.Panel) {
	d := &h.dialogue
	code := ""
	if p.Count > 2 {
		code = p.Items[1].Text
	}
	put(d, "dialogue.speaker", p.Title)
	put(d, "dialogue.speech", p.Items[0].Text)
	put(d, "dialogue.code", code)
	put(d, "dialogue.hasCode", code != "")
	put(d, "dialogue.continue", p.Items[max(0, p.Count-1)].Text)
}

func (h *screenHost) setBook(p viewui.Panel) {
	b, d := &h.book, p.Document
	lines, track := make(screen.Items, d.Visible), make(screen.Items, d.Total)
	for i := range lines {
		first := d.Offset+i == 0
		lines[i] = map[string]any{"text": p.Items[i].Text, "heading": first, "plain": !first}
	}
	for i := range track {
		track[i] = map[string]any{"inView": i >= d.Offset && i < d.Offset+d.Visible}
	}
	previous, next := p.Items[d.Visible], p.Items[d.Visible+1]
	put(b, "book.title", p.Title)
	put(b, "book.page", p.Subtitle)
	put(b, "book.lines", lines)
	put(b, "book.track", track)
	put(b, "book.previous", previous.Text)
	put(b, "book.hasPrevious", !previous.Disabled)
	put(b, "book.next", next.Text)
	put(b, "book.hasNext", !next.Disabled)
	put(b, "book.close", p.Items[d.Visible+2].Text)
}

func (h *screenHost) setMenu(p viewui.Panel) {
	m := &h.menu
	put(m, "menu.title", p.Title)
	put(m, "menu.subtitle", p.Subtitle)
	put(m, "menu.described", p.Subtitle != "")
	same := h.rows != nil && len(h.rows) == p.Count
	for i := range min(len(h.rows), p.Count) {
		same = same && h.rows[i].kind == p.Items[i].Kind
	}
	var items screen.Items
	if !same {
		h.rows = make([]menuRow, p.Count)
		items = make(screen.Items, p.Count)
		for i := range h.rows {
			h.rows[i], items[i] = newMenuRow(p.Items[i].Kind)
		}
	}
	for i := range h.rows {
		h.rows[i].set(p.Items[i], i == p.Focus)
	}
	if !same {
		put(m, "menu.rows", items)
	}
}

func newMenuRow(kind viewui.Kind) (menuRow, map[string]any) {
	no := func() state.Signal[bool] { return state.NewSignal(false) }
	r := menuRow{
		kind: kind, text: state.NewSignal(""), percent: state.NewSignal(""), part: state.NewSignal(0.0),
		on: no(), button: no(), idle: no(), field: no(), chosen: no(), enabled: no(),
	}
	return r, map[string]any{
		"text": r.text, "percent": r.percent, "part": r.part, "on": r.on,
		"button": r.button, "idleButton": r.idle, "field": r.field, "chosenField": r.chosen, "enabled": r.enabled,
		"toggle": kind == viewui.Toggle, "slider": kind == viewui.Slider, "progress": kind == viewui.Progress,
		"label": kind == viewui.Label,
	}
}

// sliderRanges has the least and the most of the sliders that do not go from
// 0 to 1.
var sliderRanges = map[string][2]float64{
	"video.scale":          {1, 1.5},
	"controls.sensitivity": {.1, 3},
	"controls.deadzone":    {.04, .48},
}

func (r *menuRow) set(item viewui.Item, chosen bool) {
	button := item.Kind == viewui.Button
	field := item.Kind == viewui.Toggle || item.Kind == viewui.Slider
	chosen = chosen && !item.Disabled
	part := float64(item.Value)
	if r, ok := sliderRanges[item.Key]; ok {
		part = (part - r[0]) / (r[1] - r[0])
	}
	r.text.Set(item.Text)
	r.percent.Set(strconv.Itoa(int(item.Value*100+.5)) + "%")
	r.part.Set(min(1, max(0, part)))
	r.on.Set(item.Value != 0)
	r.button.Set(button && chosen)
	r.idle.Set(button && !chosen)
	r.field.Set(field)
	r.chosen.Set(field && chosen)
	r.enabled.Set(!item.Disabled)
}

// Hit returns the row at a pixel of the picture, which also lights up what is there.
func (h *screenHost) Hit(x, y float32) int {
	if h.now == nil {
		return h.PanelHost.Hit(x, y)
	}
	k := min(h.scale, sharpest)
	if at := geometry.Pt(x/k, y/k); at != h.at {
		h.at = at
		h.now.window.HandleEvent(event.NewMouseEvent(event.MouseMove, event.ButtonNone, 0, at, at, event.ModNone))
	}
	if i := h.now.hit(h.last, h.at); i >= 0 && h.last.Action(i) != "" {
		return i
	}
	return -1
}
