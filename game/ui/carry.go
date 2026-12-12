package ui

import (
	"image"
	"image/color"
	"image/draw"

	"github.com/trogonengine/trogon/contracts/ui"
)

const (
	FuseIcon ui.IconID = iota + 1
	SampleIcon
)

// CarryIcons returns the HUD artwork in IconID order, with zero reserved
// for empty hands. The different silhouettes remain legible in greyscale.
func CarryIcons() []*image.RGBA {
	fuse := image.NewRGBA(image.Rect(0, 0, 32, 32))
	bottle := image.NewRGBA(fuse.Bounds())
	brass := color.RGBA{0xe6, 0xad, 0x53, 255}
	ivory := color.RGBA{0xff, 0xf5, 0xdd, 255}
	glass := color.RGBA{0x83, 0xde, 0xd4, 255}
	water := color.RGBA{0x10, 0x73, 0x80, 255}
	fill := func(dst *image.RGBA, x, y, w, h int, c color.RGBA) {
		draw.Draw(dst, image.Rect(x, y, x+w, y+h), image.NewUniform(c), image.Point{}, draw.Src)
	}
	fill(fuse, 5, 10, 22, 12, glass)
	fill(fuse, 5, 12, 22, 8, water)
	fill(fuse, 5, 15, 22, 2, ivory)
	for _, x := range []int{1, 24} {
		fill(fuse, x, 8, 7, 16, brass)
		fill(fuse, x, 10, 7, 3, ivory)
	}
	fill(bottle, 12, 3, 8, 8, glass)
	fill(bottle, 10, 1, 12, 4, brass)
	fill(bottle, 9, 10, 14, 2, glass)
	fill(bottle, 6, 12, 20, 17, glass)
	fill(bottle, 8, 29, 16, 2, glass)
	fill(bottle, 8, 16, 16, 12, water)
	fill(bottle, 10, 13, 2, 10, ivory)
	fill(bottle, 14, 19, 8, 5, ivory)
	return []*image.RGBA{nil, fuse, bottle}
}
