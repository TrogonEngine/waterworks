package roomview

import (
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/waterworks/cmd/internal/roomgi"
)

// There is one diffuse grid per packet. Follow the Keeper across door
// planes, not the trailing camera, which can swing into a neighbouring
// room. The probes sit inside the masonry, so their own bounds would
// leave an unlit strip at each threshold. Reflection probes are separate.
func (v *View) irradiance(p *gfx.FramePacket, r gfx.Renderer, feet point) {
	p.Environment.Irradiance = nil
	if preset, ok := r.(interface{ Preset() string }); ok && preset.Preset() == "Low" {
		return
	}
	x, z := feet[0], feet[2]
	switch {
	case z >= -4 && z <= 4 && x >= -4 && x <= 4:
		p.Environment.Irradiance = roomgi.Volume(1)
	case z < -4 && z >= -24.4 && x >= -3 && x <= 3 && len(v.sluiceLights) > 0:
		p.Environment.Irradiance = roomgi.Volume(2)
	case z < -24.4 && z >= -44.4 && x >= -12 && x <= 12 && v.hub.active:
		p.Environment.Irradiance = roomgi.Volume(3)
	}
}
