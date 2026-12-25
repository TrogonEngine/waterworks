package main

import (
	"image"
	"image/color"
	"image/draw"
	"math"
	"slices"

	"github.com/trogonengine/ui/offscreen"
	"github.com/trogonengine/ui/primitives"
	"github.com/trogonengine/ui/widget"

	"github.com/trogonengine/trogon/core/contracts/ui"
	toolkit "github.com/trogonengine/trogon/editor/ui"
	"github.com/trogonengine/trogon/text/shape"
	"github.com/trogonengine/waterworks/game/settings"
)

// speechKeys are the HUD texts shown as subtitles.
var speechKeys = []string{"dialogue.greeting", "hud.store"}

// gameHUD is the HUD from hud.screen with the player's subtitle size and
// background. At the default setting it adds nothing. Texts that have to be
// shaped, such as Arabic, go to the toolkit's HUD.
type gameHUD struct {
	*hudScreen
	shaped *toolkit.Prompt // nil while the screen file shows the texts

	size       float32
	background bool
	lines      map[ui.StringID]*image.RGBA

	front, back *image.RGBA
	base, line  *image.RGBA // what front shows
	width       int
}

// Load sets the texts, and chooses what draws them.
func (h *gameHUD) Load(keys []string, format func(string, int, map[string]string) string, _ []*image.RGBA, variants ...map[string]string) {
	h.hudScreen.Load(keys, format, nil, variants...)
	h.shaped = nil
	if slices.ContainsFunc(h.texts, shape.NeedsShaping) {
		h.shaped = new(toolkit.Prompt)
		h.shaped.SetShaper(new(shape.Shaper))
		h.shaped.Load(keys, format, carryIcons(), variants...)
	}
}

func (h *gameHUD) ID(key string) ui.StringID { return h.Variant(key, 0) }

func (h *gameHUD) Variant(key string, i int) ui.StringID {
	if h.shaped != nil {
		return h.shaped.Variant(key, i)
	}
	return h.hudScreen.Variant(key, i)
}

func (h *gameHUD) plain(p *ui.Packet) *image.RGBA {
	if h.shaped != nil {
		return h.shaped.Composite(p)
	}
	return h.hudScreen.Composite(p)
}

// style renders the subtitles again. Call it after Load.
func (h *gameHUD) style(a settings.Access, format func(string, int, map[string]string) string) {
	h.size, h.background, h.lines = a.SubtitleSize, a.SubtitleBackground, nil
	h.front, h.back, h.base, h.line, h.width = nil, nil, nil, nil, 0
	if h.size <= 1 && h.background {
		return
	}
	h.lines = make(map[ui.StringID]*image.RGBA)
	for _, key := range speechKeys {
		img := subtitleLine(format(key, 0, nil), 17*max(1, h.size), h.background)
		h.width = max(h.width, img.Rect.Dx())
		for i := 0; ; i++ {
			id := h.Variant(key, i)
			if id == 0 {
				break
			}
			h.lines[id] = img
		}
	}
}

// subtitleLine draws one line. Without a background the text keeps a dark
// outline, so it reads on any scene.
func subtitleLine(text string, size float32, background bool) *image.RGBA {
	ink, paper := widget.Hex(0xfff5dd), widget.Hex(0x102f31)
	render := func(c widget.Color, opts ...offscreen.Option) *image.RGBA {
		root := primitives.HBox(primitives.Text(text).MaxLines(1).FontSize(size).Color(c)).PaddingXY(20, size*.75)
		r := offscreen.NewRenderer(1, 1, append(opts, offscreen.WithFitSize(), offscreen.WithMaxSize(1900, 200))...)
		r.Render(root)
		return r.Image()
	}
	// The toolkit's font has no glyphs for text that needs shaping.
	if sh := new(shape.Shaper); sh.NeedsShaping(text) {
		line := sh.Layout(text, float64(size), false)
		ascent, descent, _, _ := line.Box()
		padX, padY := 20., float64(size)*.75
		w, h := int(math.Ceil(line.Width()+2*padX)), int(math.Ceil(ascent+descent+2*padY))
		render = func(c widget.Color, _ ...offscreen.Option) *image.RGBA {
			return line.Render(w, h, padX, padY+ascent, rgba(c))
		}
		if background {
			out := image.NewRGBA(image.Rect(0, 0, w, h))
			draw.Draw(out, out.Rect, image.NewUniform(rgba(paper)), image.Point{}, draw.Src)
			draw.Draw(out, out.Rect, render(ink), image.Point{}, draw.Over)
			return out
		}
	}
	if background {
		return render(ink, offscreen.WithBackground(paper))
	}
	clear := offscreen.WithBackground(widget.ColorTransparent)
	fill, edge := render(ink, clear), render(paper, clear)
	out := image.NewRGBA(fill.Rect)
	for y := -2; y <= 2; y++ {
		for x := -2; x <= 2; x++ {
			draw.Draw(out, out.Rect.Add(image.Pt(x, y)), edge, edge.Rect.Min, draw.Over)
		}
	}
	draw.Draw(out, out.Rect, fill, fill.Rect.Min, draw.Over)
	return out
}

func rgba(c widget.Color) color.RGBA {
	b := func(v float32) uint8 { return uint8(v*255 + .5) }
	return color.RGBA{b(c.R), b(c.G), b(c.B), 255} // opaque
}

// Composite puts a styled subtitle under the other lines. Like the
// toolkit's HUD, it keeps two buffers, because the renderer caches uploads by
// image.
func (h *gameHUD) Composite(p *ui.Packet) *image.RGBA {
	if p == nil || h.lines[p.Subtitle] == nil {
		return h.plain(p)
	}
	line := h.lines[p.Subtitle]
	rest := *p
	rest.Subtitle = 0
	base := h.plain(&rest)
	if base == h.base && line == h.line && h.front != nil {
		return h.front
	}
	const gap = 4
	size := image.Rect(0, 0, h.width, line.Rect.Dy())
	if base != nil {
		size = image.Rect(0, 0, max(h.width, base.Rect.Dx()), base.Rect.Dy()+gap+line.Rect.Dy())
	}
	if h.back == nil || h.back.Rect != size {
		h.back = image.NewRGBA(size)
	}
	dst := h.back
	clear(dst.Pix)
	centre := func(img *image.RGBA, y int) {
		x := (size.Dx() - img.Rect.Dx()) / 2
		draw.Draw(dst, image.Rect(x, y, x+img.Rect.Dx(), y+img.Rect.Dy()), img, img.Rect.Min, draw.Src)
	}
	if base != nil {
		centre(base, 0)
	}
	centre(line, size.Dy()-line.Rect.Dy())
	h.front, h.back, h.base, h.line = dst, h.front, base, line
	return dst
}
