package roomview

import (
	"uuid"

	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/waterworks/cmd/internal/roomgi"
	"github.com/trogonengine/waterworks/game/rooms"
)

// entryProbe stays resident on the upper landing where the open hall is
// still visible. The other rooms keep their own indirect lighting.
type entryProbe struct {
	placement gfx.ProbePlacement
	renderer  gfx.Renderer
	door      uuid.UUID
	powered   bool
}

func (e *entryProbe) build(door uuid.UUID) error {
	fixtures, err := rooms.EntryLighting()
	if err != nil {
		return err
	}
	e.close()
	e.door, e.placement = door, fixtures.Probe
	return nil
}

func (e *entryProbe) close() {
	if e.renderer != nil {
		_ = e.renderer.DestroyProbe(e.placement.Probe)
		e.renderer, e.placement.Probe = nil, 0
	}
}

func (e *entryProbe) draw(p *gfx.FramePacket, r gfx.Renderer, pos point, powered bool) error {
	p.Environment.IBL = nil
	if e.renderer != nil && e.renderer != r {
		e.close()
	}
	// Enter at the upper landing, retire a metre further down the stair
	// to avoid repeated captures when pacing across the seam.
	limit := float32(-7.2)
	if e.renderer != nil {
		limit--
	}
	if pos[2] < limit {
		e.close()
		return nil
	}
	// Retire the baked sky and the probe that saw it at the same boundary.
	if cfg, ok := r.(interface{ EnvironmentSize() uint32 }); ok {
		p.Environment.IBL = roomgi.Daylight(cfg.EnvironmentSize())
	}
	if e.renderer == nil {
		// The door, floor and walls share one block upload. A capture
		// before extraction sees that mesh would cache an empty hall.
		ready := false
		for _, inst := range p.Instances {
			if inst.Entity == e.door {
				ready = true
				break
			}
		}
		if !ready {
			return nil
		}
		id, err := r.CreateProbe("entry.hall")
		if err != nil {
			return err
		}
		e.renderer, e.placement.Probe, e.powered = r, id, powered
	} else if e.powered != powered {
		// An open or restored breaker changes the room's lamp lighting.
		if err := r.CaptureProbe(e.placement.Probe); err != nil {
			e.close()
			return err
		}
		e.powered = powered
	}
	p.Probes = append(p.Probes, e.placement)
	return nil
}
