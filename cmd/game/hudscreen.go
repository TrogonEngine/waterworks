package main

import (
	"image"
	"image/draw"
	"image/png"
	"io/fs"
	"slices"
	"time"

	viewui "github.com/trogonengine/core/contracts/ui"
	menu "github.com/trogonengine/waterworks/game/ui"
)

// hudWidth and hudHeight are in points. A narrow window leaves less.
const hudWidth, hudHeight = 1000, 220

// hudPictures is how many pictures a hudScreen keeps at most, and hudBytes how
// much they may take. One has 0.9 MB at 1280 × 720 and 3.7 MB at 3840 × 2160.
const hudPictures, hudBytes = 32, 64 << 20

// carryFiles are the pictures of what is in the player's hands, by icon.
var carryFiles = [...]string{menu.FuseIcon: "fuse.png", menu.SampleIcon: "bottle.png"}

// carryIcons reads them for a HUD that is not from a file.
func carryIcons() []*image.RGBA {
	icons := make([]*image.RGBA, len(carryFiles))
	for i, name := range carryFiles {
		if name == "" {
			continue
		}
		f, err := ownScreens().Open(name)
		if err != nil {
			panic(err) // it is part of the program
		}
		img, err := png.Decode(f)
		if err != nil {
			panic(err)
		}
		icons[i] = image.NewRGBA(img.Bounds())
		draw.Draw(icons[i], icons[i].Rect, img, img.Bounds().Min, draw.Src)
		_ = f.Close()
	}
	return icons
}

// hudScreen draws the HUD from hud.screen. It keeps what it has drawn, so
// that text that comes back costs nothing, and a picture never changes.
type hudScreen struct {
	page  page
	ids   []map[string]viewui.StringID // by variant
	texts []string                     // by id
	drawn map[hudState]*image.RGBA
	size  image.Point // in points
	scale float32     // pixels of a point in the window
}

// hudState is what a packet shows, apart from the fade.
type hudState struct {
	lines   [4]viewui.StringID // objective, prompt, subtitle and caption
	carried viewui.IconID
}

// newHUDScreen opens the HUD of a folder. With every, it looks for changes of
// it that often.
func newHUDScreen(files fs.FS, every time.Duration) (*hudScreen, error) {
	h := &hudScreen{page: page{values: map[string]any{}}}
	h.Load(nil, nil, nil)
	h.set(hudState{})
	if err := h.page.open("hud.screen", files, every); err != nil {
		return nil, err
	}
	h.Resize(1280, 720, 1)
	return h, nil
}

// Resize draws for a window of so many pixels, with scale pixels for a point.
func (h *hudScreen) Resize(width, height int, scale float32) {
	size := image.Pt(min(hudWidth, int(float32(width)*.93/scale)), min(hudHeight, int(float32(height)*.9/scale)))
	if size == h.size && scale == h.scale {
		return
	}
	h.size, h.scale = size, scale
	h.page.window.Resize(size.X, size.Y, float64(min(scale, sharpest)))
	clear(h.drawn)
}

// PictureScale returns the pixels of the window for one of a picture.
func (h *hudScreen) PictureScale() float32 { return h.scale / min(h.scale, sharpest) }

// Close stops the search for changes.
func (h *hudScreen) Close() { h.page.window.Close() }

// Load sets the texts. The file has the icons.
func (h *hudScreen) Load(keys []string, format func(string, int, map[string]string) string, _ []*image.RGBA, variants ...map[string]string) {
	if len(variants) == 0 {
		variants = []map[string]string{nil}
	}
	h.ids, h.texts, h.drawn = nil, []string{""}, map[hudState]*image.RGBA{}
	for _, args := range variants {
		ids := make(map[string]viewui.StringID, len(keys))
		for _, key := range keys {
			text := format(key, 0, args)
			i := slices.Index(h.texts, text)
			if i < 0 {
				i = len(h.texts)
				h.texts = append(h.texts, text)
			}
			ids[key] = viewui.StringID(i)
		}
		h.ids = append(h.ids, ids)
	}
}

func (h *hudScreen) ID(key string) viewui.StringID { return h.Variant(key, 0) }

func (h *hudScreen) Variant(key string, i int) viewui.StringID {
	if i < 0 || i >= len(h.ids) {
		return 0
	}
	return h.ids[i][key]
}

func (h *hudScreen) set(s hudState) {
	for i, name := range [...][2]string{
		{"hud.objective", "hud.hasObjective"}, {"hud.prompt", "hud.hasPrompt"},
		{"hud.subtitle", "hud.hasSubtitle"}, {"hud.caption", "hud.hasCaption"},
	} {
		put(&h.page, name[0], h.texts[s.lines[i]])
		put(&h.page, name[1], s.lines[i] != 0)
	}
	icon := carryFiles[s.carried]
	put(&h.page, "hud.carried", icon)
	put(&h.page, "hud.carrying", icon != "")
}

// Composite returns the picture for a packet without its fade.
func (h *hudScreen) Composite(p *viewui.Packet) *image.RGBA {
	if p == nil || !p.HasHUD() {
		return nil
	}
	s := hudState{[4]viewui.StringID{p.Objective, p.Prompt, p.Subtitle, p.Caption}, p.Carried}
	if h.page.window.Changed() {
		clear(h.drawn) // a saved file
	}
	if img := h.drawn[s]; img != nil {
		return img
	}
	for _, old := range h.drawn { // all have one size
		if n := len(h.drawn); n == hudPictures || (n+1)*len(old.Pix) > hudBytes {
			clear(h.drawn)
		}
		break
	}
	h.set(s)
	now, _ := h.page.window.Draw()
	// Widgets that are new may ask for a few frames.
	for range 8 {
		if !h.page.window.Changed() {
			break
		}
		now, _ = h.page.window.Draw()
	}
	// The canvas leaves 34 pixels below the picture. These make it 34 points.
	img := image.NewRGBA(image.Rect(0, 0, now.Rect.Dx(), now.Rect.Dy()+max(0, int(34*(min(h.scale, sharpest)-1)+.5))))
	copy(img.Pix, now.Pix)
	h.drawn[s] = img
	return img
}
