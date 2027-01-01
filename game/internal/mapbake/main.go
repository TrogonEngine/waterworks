// Command mapbake builds the plans from the authored floor footprints
// and the same valve order the simulation checks.
package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"os"

	"github.com/trogonengine/trogon/assets/bake"
	"github.com/trogonengine/trogon/core/contracts/assets"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/waterworks/game/mapart"
	"github.com/trogonengine/waterworks/game/rooms"
	"github.com/trogonengine/waterworks/game/session"
)

type rect struct{ x, y, w, h int }
type rgb [3]byte

func brass() rgb { return rgb{209, 157, 79} }
func ink() rgb   { return rgb{16, 45, 55} }
func paper() rgb { return rgb{234, 211, 155} }
func water() rgb { return rgb{28, 113, 128} }

func footprints() ([]rect, error) {
	bundle, err := rooms.Sources()
	if err != nil {
		return nil, err
	}
	var out []rect
	for _, data := range bundle.Scenes {
		var scene struct {
			Entities []struct {
				Components struct {
					Name struct{ Text string }                `json:"world.name"`
					Tr   struct{ Position, Scale [3]float64 } `json:"world.transform"`
				}
			}
		}
		if err := json.Unmarshal(data, &scene); err != nil {
			return nil, err
		}
		for _, e := range scene.Entities {
			c := e.Components
			switch c.Name.Text {
			case "floor", "lower landing", "mid landing", "upper landing", "pump floor", "gallery floor", "store floor", "map floor":
				p, s := c.Tr.Position, c.Tr.Scale
				out = append(out, rect{440 + int(p[0]*8), 224 + int((p[2]+30)*5), int(s[0] * 4), int(s[2] * 2.5)})
			}
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no room footprints")
	}
	return out, nil
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}
func square(x int) int { return x * x }

// Coordinates are in a 1000 by 500 drafting grid. Rings, pipes and
// numerals remain part of the albedo down to the smallest readable mip.
func plan(surface, x, y int, layout []rect) rgb {
	c := ink()
	if x%25 == 0 || y%25 == 0 {
		c = rgb{28, 64, 73}
	}
	if x < 12 || x >= 988 || y < 12 || y >= 488 {
		return brass()
	}
	if x < 20 || x >= 980 || y < 20 || y >= 480 {
		return ink()
	}
	if x == 20 || x == 979 || y == 20 || y == 479 {
		return paper()
	}
	if surface == mapart.Great {
		for _, r := range layout {
			d := max(abs(x-r.x)-r.w, abs(y-r.y)-r.h)
			if d <= 0 {
				c = rgb{32, 74, 84}
				if d >= -2 {
					c = rgb{139, 152, 127}
				}
			}
		}
	} else {
		for i := range 3 {
			dx := x - 230 - i*270
			if abs(dx) < 100 && abs(y-250) < 157 {
				c = water()
			}
			if abs(dx) < 94 && abs(y-250) < 151 {
				c = ink()
			}
			if abs(dx) < 32 && abs(y-250) > 118 && abs(y-250) < 135 {
				c = brass()
			}
		}
	}
	if abs(y-250) < 5 && abs(x-500) < 410 {
		c = brass()
	}
	for j, i := range session.ValveOrder() {
		dx, dy := x-230-j*270, y-250
		d := square(dx) + square(dy)
		if d < square(104) {
			c = brass()
		}
		if d < square(100) {
			c = ink()
		}
		if d < square(94) && d > square(91) {
			c = paper()
		}
		if abs(y-395) < 11 {
			for n := range j + 1 {
				if abs(dx-(2*n-j)*10) < 5 {
					return paper()
				}
			}
		}
		switch i {
		case 0:
			if d < square(68) {
				return rgb{26, 173, 255}
			}
		case 1:
			if max(abs(dx), abs(dy)) < 62 {
				return rgb{40, 219, 131}
			}
		case 2:
			if abs(dx)+abs(dy) < 88 {
				return rgb{255, 180, 27}
			}
		}
	}
	return c
}

func valley(x, y int) rgb {
	dx, dy := x-500, y-250
	d := square(dx) + square(dy*2)
	if d > square(472) {
		return ink()
	}
	if d > square(457) {
		return brass()
	}
	if d < square(150) || abs(dx+dy*2+(y%60-30)*(y%60-30)/24) < 44 {
		return water()
	}
	if (d/9000)%4 == 0 {
		return paper()
	}
	if (d/9000)%2 == 0 {
		return rgb{60, 117, 109}
	}
	return rgb{40, 85, 86}
}

func pixels(l mapart.Layer, layout []rect) []byte {
	w, h := int(l.Width), int(l.Height)
	b := make([]byte, w*h*4)
	for y := range h {
		for x := range w {
			u, v := 1000*x/w, 500*y/h
			tile := 32
			if l.Surface == mapart.Floor {
				tile = 64
			}
			edge := min(x%tile, y%tile)
			var c rgb
			switch l.Format {
			case gfx.FormatBC5RGUnorm:
				slope := func(a int) byte {
					switch a % tile {
					case 0, 1:
						return 110
					case tile - 2, tile - 1:
						return 146
					}
					return 128
				}
				c = rgb{slope(x), slope(y), 255}
			case gfx.FormatBC7RGBAUnorm:
				c = rgb{255, 86, 12}
				if edge < 2 {
					c = rgb{157, 206, 0}
				}
			default:
				if l.Surface == mapart.Floor || l.Surface == mapart.Valley {
					c = valley(u, v)
				} else {
					c = plan(l.Surface, u, v, layout)
				}
				if l.Surface == mapart.Floor && edge < 3 {
					c = ink()
				}
				if (x+3*y)%16 == 0 {
					for i := range c {
						c[i] -= c[i] / 12
					}
				}
			}
			at := 4 * (w*y + x)
			b[at], b[at+1], b[at+2], b[at+3] = c[0], c[1], c[2], 255
		}
	}
	return b
}

func build() error {
	layout, err := footprints()
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	var total int
	for _, l := range mapart.Layers() {
		s := bake.TextureSettings{NormalMap: l.Format == gfx.FormatBC5RGUnorm}
		if l.Format == gfx.FormatBC7RGBAUnorm {
			s.ColorSpace = "linear"
		}
		t, warn, err := bake.BakeTexture(l.Name, pixels(l, layout), int(l.Width), int(l.Height), s, assets.DefaultLimits())
		if err != nil || len(warn) > 0 {
			return fmt.Errorf("%s: %v %v", l.Name, warn, err)
		}
		if t.Width != l.Width || t.Height != l.Height || len(t.Mips) != int(gfx.MipCount(l.Width, l.Height)) {
			return fmt.Errorf("incomplete %s", l.Name)
		}
		for i, m := range t.Mips {
			f, err := z.Create(l.Path(uint32(i)))
			if err != nil {
				return err
			}
			if _, err := f.Write(m); err != nil {
				return err
			}
			total += len(m)
		}
	}
	if err := z.Close(); err != nil {
		return err
	}
	fmt.Printf("map room: %d BC bytes, %d packed bytes\n", total, buf.Len())
	return os.WriteFile("maps.zip", buf.Bytes(), 0644)
}

func main() {
	if err := build(); err != nil {
		panic(err)
	}
}
