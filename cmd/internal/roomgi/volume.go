// Package roomgi serves baked diffuse irradiance for Waterworks.
package roomgi

import (
	_ "embed"
	"encoding/binary"
	"strings"

	"github.com/trogonengine/trogon/core/contracts/gfx"
)

//go:generate go run ./gen

//go:embed volumes.bin
var data string

var volumes = decode(data)

// Volume returns the shared, read-only probes of the shipped room. The
// renderer caches uploads by pointer. Rooms without a bake return nil.
func Volume(room int) *gfx.IrradianceVolume {
	if room < 1 || room > len(volumes) {
		return nil
	}
	return &volumes[room-1]
}

func decode(data string) [3]gfx.IrradianceVolume {
	var out [3]gfx.IrradianceVolume
	r := strings.NewReader(data)
	for i := range out {
		v := &out[i]
		var res [3]uint16
		for _, dst := range []any{&v.Min, &v.Max, &res} {
			if err := binary.Read(r, binary.LittleEndian, dst); err != nil {
				panic(err)
			}
		}
		n := 1
		for axis, d := range res {
			if d == 0 || n > gfx.MaxIrradianceProbes/int(d) {
				panic("roomgi: invalid grid")
			}
			n *= int(d)
			v.Res[axis] = int(d)
		}
		v.Version = 1
		v.SH = make([][4][3]float32, n)
		if err := binary.Read(r, binary.LittleEndian, v.SH); err != nil {
			panic(err)
		}
	}
	if r.Len() != 0 {
		panic("roomgi: trailing data")
	}
	return out
}
