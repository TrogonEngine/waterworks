package main

import (
	"errors"
	"fmt"
	"uuid"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/core/contracts/world"
)

// addBlock uses the same unit cube (block.gltf mesh/0) and plaster
// material as the Waterworks walls. Play derives the box collider from
// the authored mesh transform, so no separate physics edit is needed.
func (e *editor) addBlock() error {
	if e.play != nil {
		return errors.New("stop Play before adding a block")
	}
	st, _ := world.StoreOf(e.doc.World())
	used := make(map[string]bool, st.Len())
	occupied := make(map[vec]bool)
	for i := range st.Len() {
		obj := st.At(i)
		if st.Has(obj, gfx.MeshInstanceComponentID) {
			if t, ok := st.Get(obj, world.GlobalTransformComponentID).(*world.GlobalTransform); ok {
				occupied[t.Position] = true
			}
		}
		if n, ok := st.Get(obj, world.NameComponentID).(*world.Name); ok {
			used[n.Text.String()] = true
		}
	}
	name := "Block 1"
	for i := 2; used[name]; i++ {
		name = fmt.Sprintf("Block %d", i)
	}
	position := vec{e.focus[0], .5, e.focus[2]}
	// Repeated clicks at one focus should expose each new block. Alternate
	// right and left of the target without changing the user's camera.
	for i := 1; occupied[position]; i++ {
		offset := float32((i+1)/2) * 1.25
		if i%2 == 0 {
			offset = -offset
		}
		position[0] = e.focus[0] + offset
		if i > len(occupied) && occupied[position] {
			return errors.New("move the camera closer to the origin before adding a block")
		}
	}
	id, err := e.doc.Spawn("Add block", []world.SceneComponent{
		{Name: "world.name", Fields: []world.SceneField{{ID: 1, Value: core.TextValue(core.MustText(name))}}},
		{Name: "world.transform", Fields: []world.SceneField{{ID: 1, Value: core.Vec3Value(position)}}},
		{Name: "gfx.mesh_instance", Fields: []world.SceneField{
			{ID: 1, Value: core.UUIDValue(uuid.MustParse("f95db441-2f66-8943-8381-5895383ed36d"))},
			{ID: 2, Value: core.UUIDValue(uuid.MustParse("dd2771df-356a-4913-bd4c-331b3937d106"))},
		}},
	})
	// A journal flush error can follow a successful insertion.
	if id != (uuid.UUID{}) {
		if syncErr := e.syncRows(map[uuid.UUID]uuid.UUID{id: id}); syncErr != nil {
			return errors.Join(err, syncErr)
		}
		e.refresh()
	}
	return err
}
