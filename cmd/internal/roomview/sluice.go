package roomview

import (
	"fmt"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/trogon/render/testscene"
	"github.com/trogonengine/waterworks/cmd/internal/roomgi/layout"
	"github.com/trogonengine/waterworks/game/session"
)

// The streaming session appends the sluice after the permanently resident
// blocks. Publish the matching meshes at a presentation safe point. A
// checkpoint rewind may also remove the entire tail.
func (c *View) syncSluice(st world.Store, blocks []session.Block) (err error) {
	if len(blocks) < c.baseBlocks {
		return fmt.Errorf("roomview: missing resident blocks")
	}
	tail := blocks[c.baseBlocks:]
	if len(c.sluice) == len(tail) {
		return nil
	}
	for _, e := range c.sluiceLights {
		if err := st.Destroy(e); err != nil {
			return err
		}
	}
	c.sluiceLights = c.sluiceLights[:0]
	for _, e := range c.sluice {
		if err := st.Destroy(e); err != nil {
			return err
		}
	}
	c.sluice = c.sluice[:0]
	defer func() {
		if err != nil {
			for _, e := range c.sluice {
				_ = st.Destroy(e)
			}
			c.sluice = c.sluice[:0]
		}
	}()
	for _, b := range tail {
		e, err := st.Spawn(b.ID)
		if err != nil {
			return err
		}
		c.sluice = append(c.sluice, e)
		raw, err := st.Add(e, world.TransformComponentID)
		if err != nil {
			return err
		}
		tr := world.IdentityTransform()
		tr.Position, tr.Rotation, tr.Scale = b.Center, b.Rotation, b.Size.Mul(.5)
		*raw.(*world.Transform) = tr
		raw, err = st.Add(e, gfx.MeshInstanceComponentID)
		if err != nil {
			return err
		}
		*raw.(*gfx.MeshInstance) = gfx.MeshInstance{Mesh: testscene.MeshGUID(testscene.ShapeCube).UUID(), Color: layout.Stone().Vec4(1)}
	}
	if len(tail) > 0 {
		return c.addSluiceLights(st)
	}
	return nil
}

const sluiceLampCount = layout.SluiceLampCount

// Reserve two stable presentation IDs per fixture, including when the
// corridor is absent at startup.
func (c *View) addSluiceLights(st world.Store) (err error) {
	defer func() {
		if err != nil {
			for _, e := range c.sluiceLights {
				_ = st.Destroy(e)
			}
			c.sluiceLights = c.sluiceLights[:0]
		}
	}()
	for i := range sluiceLampCount {
		sign := float32(i%2*2 - 1)
		pos, light := layout.SluiceLamp(i)
		for part := range 2 {
			e, err := st.Spawn(testscene.EntityID(c.lampBase + i*2 + part + 1))
			if err != nil {
				return err
			}
			c.sluiceLights = append(c.sluiceLights, e)
			raw, err := st.Add(e, world.TransformComponentID)
			if err != nil {
				return err
			}
			tr := world.IdentityTransform()
			tr.Position = pos
			if part == 0 {
				tr.Position[0] = sign * 2.89
				tr.Scale = point{.11, .16, .21}
			}
			*raw.(*world.Transform) = tr
			if part == 0 {
				raw, err = st.Add(e, gfx.MeshInstanceComponentID)
				if err != nil {
					return err
				}
				*raw.(*gfx.MeshInstance) = gfx.MeshInstance{Mesh: testscene.MeshGUID(testscene.ShapeCube).UUID(), Color: mgl32.Vec4{.86, .43, .09, 1}}
			} else {
				raw, err = st.Add(e, gfx.SceneLightComponentID)
				if err != nil {
					return err
				}
				*raw.(*gfx.SceneLight) = light
			}
		}
	}
	return nil
}
