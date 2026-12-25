// Package mapart describes the texture set of the Waterworks map room.
package mapart

import (
	"fmt"

	"github.com/trogonengine/trogon/core/contracts/gfx"
)

const (
	Great = iota
	Pumps
	Valley
	Floor
	Count
)

type Layer struct {
	Name          string
	Surface       int
	Width, Height uint32
	Format        gfx.TextureFormat
}

func (l Layer) Path(level uint32) string { return fmt.Sprintf("%s/%02d.bc", l.Name, level) }

// Layers lists the maps in upload order. The largest upload follows the smaller sheets.
func Layers() [9]Layer {
	const albedo = gfx.FormatBC7RGBAUnormSRGB
	const normal = gfx.FormatBC5RGUnorm
	return [9]Layer{
		{"great-normal", Great, 2048, 1024, normal},
		{"pump-normal", Pumps, 2048, 2048, normal},
		{"valley-normal", Valley, 2048, 2048, normal},
		{"floor-normal", Floor, 4096, 4096, normal},
		{"floor-orm", Floor, 2048, 2048, gfx.FormatBC7RGBAUnorm},
		{"pump", Pumps, 4096, 4096, albedo},
		{"valley", Valley, 4096, 4096, albedo},
		{"floor", Floor, 4096, 4096, albedo},
		{"great", Great, 8192, 4096, albedo},
	}
}
