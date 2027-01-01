package roomview

import (
	"bytes"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/core/contracts/world"
	store "github.com/trogonengine/trogon/core/world"
	"github.com/trogonengine/waterworks/game/rooms"
)

// ApplyLights copies authored lights from the same room snapshots as
// Play's colliders, including unsaved rooms outside the active tab.
func (c *View) ApplyLights(v world.Store, sources *rooms.Bundle) error {
	return c.applyLights(v, sources.Scenes)
}

func (c *View) applyLights(v world.Store, scenes [][]byte) error {
	for _, data := range scenes {
		if !bytes.Contains(data, []byte(`"gfx.light"`)) {
			continue
		}
		sc, err := world.ParseScene(data, v.Types(), world.SceneMigrations())
		if err != nil {
			return err
		}
		sc.Instances = nil
		st := store.NewStore(v.Types())
		if _, err = world.Instantiate(st, sc, core.ScenePersist); err != nil {
			return err
		}
		for _, ent := range sc.Entities {
			obj, _ := st.Lookup(ent.ID)
			l, ok := st.Get(obj, gfx.SceneLightComponentID).(*gfx.SceneLight)
			if !ok {
				continue
			}
			g, ok := st.Get(obj, world.GlobalTransformComponentID).(*world.GlobalTransform)
			if !ok {
				continue
			}
			if n, ok := st.Get(obj, world.NameComponentID).(*world.Name); ok && n.Text.String() == "slate lamp" && c.gallery.enabled {
				*v.Get(c.gallery.lampLight, gfx.SceneLightComponentID).(*gfx.SceneLight) = *l
				continue
			}
			e, err := v.Spawn(ent.ID)
			if err != nil {
				return err
			}
			raw, err := v.Add(e, world.TransformComponentID)
			if err != nil {
				return err
			}
			tr := world.IdentityTransform()
			tr.Position, tr.Rotation = g.Position, g.Rotation
			*raw.(*world.Transform) = tr
			raw, err = v.Add(e, gfx.SceneLightComponentID)
			if err != nil {
				return err
			}
			*raw.(*gfx.SceneLight) = *l
		}
	}
	v.Propagate()
	return nil
}
