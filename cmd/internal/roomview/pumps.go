package roomview

import (
	"fmt"
	"uuid"

	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/waterworks/game/session"
)

// The geometric primitives are level-wide builtins. Keep their original
// transforms and stable IDs, never pointers into the presentation store.
type pumpPart struct {
	id        uuid.UUID
	transform world.Transform
	mesh      gfx.MeshInstance
	light     gfx.SceneLight
	isLight   bool
}

type pumpView struct {
	parts  []pumpPart
	live   []world.Entity
	slots  []int
	active bool
}

// These handles belong to the pump hall even when their animation lives
// with the mechanism on the far side of the door.
func (c *View) pumpHandles() [13]*world.Entity {
	return [13]*world.Entity{
		&c.maps.door, &c.gallery.door, &c.stock.doors[0], &c.stock.doors[1],
		&c.maps.needle[0], &c.maps.needle[1], &c.maps.needle[2],
		&c.rotors[0], &c.rotors[1], &c.rotors[2],
		&c.pumps[0], &c.pumps[1], &c.pumps[2],
	}
}

func (c *View) rememberPumps(st world.Store) error {
	h := c.pumpHandles()
	return remember(st, &c.hub, h[:])
}

// remember records a deferred room's live parts and which of them the
// handles point at, so sync can spawn them again under the same IDs.
func remember(st world.Store, p *pumpView, handles []*world.Entity) error {
	p.active = true
	p.slots = make([]int, len(handles))
	for i, e := range p.live {
		part := pumpPart{id: st.ID(e), transform: *st.Get(e, world.TransformComponentID).(*world.Transform)}
		if light, ok := st.Get(e, gfx.SceneLightComponentID).(*gfx.SceneLight); ok {
			part.light, part.isLight = *light, true
		} else if mesh, ok := st.Get(e, gfx.MeshInstanceComponentID).(*gfx.MeshInstance); ok {
			part.mesh = *mesh
		} else {
			return fmt.Errorf("pump part %s missing presentation component", part.id)
		}
		p.parts = append(p.parts, part)
		for j, h := range handles {
			if *h == e {
				p.slots[j] = i + 1
			}
		}
	}
	return nil
}

// Only the closed entry door occludes every route to the pump hall.
// In particular, keep the vestibule and seals while inside the store.
func (p *pumpView) needed(sim *session.Session) bool {
	if len(p.parts) == 0 {
		return true
	}
	h := sim.Hall()
	return sim.Position()[2] <= -3.4 || h.Door > 0 || (h.Powered && h.OnPlate)
}

func (c *View) syncPumps(st world.Store, needed bool) error {
	h := c.pumpHandles()
	return sync(st, &c.hub, h[:], needed)
}

// sync destroys or respawns a deferred room's parts and repoints handles.
func sync(st world.Store, p *pumpView, handles []*world.Entity, needed bool) (err error) {
	if needed == p.active || p.parts == nil && p.live == nil {
		return nil
	}
	if !needed {
		for _, e := range p.live {
			if !st.Alive(e) {
				return fmt.Errorf("pump hall lost presentation entity")
			}
		}
		for _, e := range p.live {
			if err := st.Destroy(e); err != nil {
				return err
			}
		}
		p.live = p.live[:0]
		p.active = false
		return nil
	}
	defer func() {
		if err != nil {
			for _, e := range p.live {
				_ = st.Destroy(e)
			}
			p.live = p.live[:0]
		}
	}()
	for _, part := range p.parts {
		e, err := st.Spawn(part.id)
		if err != nil {
			return err
		}
		p.live = append(p.live, e)
		raw, err := st.Add(e, world.TransformComponentID)
		if err != nil {
			return err
		}
		*raw.(*world.Transform) = part.transform
		if part.isLight {
			raw, err = st.Add(e, gfx.SceneLightComponentID)
			if err != nil {
				return err
			}
			*raw.(*gfx.SceneLight) = part.light
		} else {
			raw, err = st.Add(e, gfx.MeshInstanceComponentID)
			if err != nil {
				return err
			}
			*raw.(*gfx.MeshInstance) = part.mesh
		}
	}
	for j, h := range handles {
		if n := p.slots[j]; n != 0 {
			*h = p.live[n-1]
		}
	}
	p.active = true
	return nil
}
