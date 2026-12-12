package rooms

import (
	"crypto/sha256"
	"fmt"
	"strconv"
	"strings"

	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/contracts/gfx"
	"github.com/trogonengine/trogon/contracts/world"
)

// Bundle owns the scene bytes and prefab source bytes for one level load.
type Bundle struct {
	Scenes      [][]byte
	SceneIDs    []uuid.UUID          // parallel to Scenes, zero for a standalone document
	RoomFiles   []string             // in Scenes order, excluding the root level
	PrefabFiles map[string]uuid.UUID // Sidecar identities for nested document recovery.
	prefabs     map[uuid.UUID][]byte
	assets      [32]byte
	Stock       *Stock
	Cache       *LayoutCache
}

type Item struct {
	ID       uuid.UUID
	Position mgl32.Vec3
}
type Stock struct {
	Racks   [12]Item
	Shelves [12][10]Item
	Bottles [12][10][75]Item
	Tint    [12][10][75]mgl32.Vec4
}

// A bounded cache of immutable placements. Editing any prefab, scene
// override or GUID invalidates it on the next Play.
type LayoutCache struct {
	key   [32]byte
	stock *Stock
}

func (b *Bundle) Inventory(data []byte) (*Stock, error) {
	layout := b.Cache
	if layout == nil {
		layout = &LayoutCache{}
		b.Cache = layout
	}
	digest := sha256.Sum256(data)
	key := sha256.Sum256(append(digest[:], b.assets[:]...))
	if layout.key == key && layout.stock != nil {
		b.Stock = layout.stock
		return b.Stock, nil
	}
	// Resolve presentation-only fields here. The physics scene reader
	// uses only engine types and never reads a renderer component.
	types := world.NewTypes()
	for _, ct := range append(world.EngineTypes(), world.Define[gfx.MeshInstance](gfx.DefaultMeshInstance())) {
		if err := types.Add(ct); err != nil {
			return nil, err
		}
	}
	sc, err := world.ParseScene(data, types, nil)
	if err != nil {
		return nil, err
	}
	flat, diags, err := world.Expand(sc, b.PrefabSource(types), types)
	if err != nil {
		return nil, err
	}
	if len(diags) != 0 || len(flat.Entities) > 10000 {
		return nil, fmt.Errorf("invalid stock prefab expansion")
	}
	type node struct {
		name   string
		tint   mgl32.Vec4
		parent uuid.UUID
		local  world.Transform
	}
	nodes := make(map[uuid.UUID]node, len(flat.Entities))
	for _, e := range flat.Entities {
		n := node{local: world.IdentityTransform()}
		for _, c := range e.Components {
			for _, f := range c.Fields {
				switch c.Name {
				case "gfx.mesh_instance":
					if f.ID == 3 {
						n.tint = f.Value.Vec4()
					}
				case "world.name":
					n.name = f.Value.Text().String()
				case "world.parent":
					n.parent = f.Value.UUID()
				case "world.transform":
					if err := n.local.SetField(f.ID, f.Value); err != nil {
						return nil, err
					}
				}
			}
		}
		nodes[e.ID] = n
	}
	index := func(name, prefix string, limit int) int {
		v, err := strconv.Atoi(strings.TrimPrefix(name, prefix+" "))
		if err != nil || v < 1 || v > limit || !strings.HasPrefix(name, prefix+" ") {
			return -1
		}
		return v - 1
	}
	out := new(Stock)
	total := 0
	for _, e := range flat.Entities {
		n := nodes[e.ID]
		if !strings.HasPrefix(n.name, "bottle ") {
			continue
		}
		shelf := nodes[n.parent]
		rack := nodes[shelf.parent]
		aisle := nodes[rack.parent]
		root := nodes[aisle.parent]
		i, j, k := index(aisle.name, "aisle", 12), index(shelf.name, "shelf", 10), index(n.name, "bottle", 75)
		if min(i, j, k) < 0 || out.Bottles[i][j][k].ID != (uuid.UUID{}) || index(rack.name, "rack", 12) != i {
			return nil, fmt.Errorf("invalid or duplicate bottle address %s", e.ID)
		}
		tr := world.GlobalTransform{Position: root.local.Position, Rotation: root.local.Rotation, Scale: root.local.Scale}
		tr = world.Compose(world.Compose(tr, aisle.local), rack.local)
		out.Racks[i] = Item{shelf.parent, tr.Position}
		tr = world.Compose(tr, shelf.local)
		out.Shelves[i][j] = Item{n.parent, tr.Position}
		out.Tint[i][j][k] = n.tint
		out.Bottles[i][j][k] = Item{e.ID, world.Compose(tr, n.local).Position}
		total++
	}
	if total != 9000 {
		return nil, fmt.Errorf("store has %d bottles, want 9000", total)
	}
	layout.key, layout.stock = key, out
	b.Stock = out
	return out, nil
}

// PrefabSource parses only referenced assets, sharing immutable input
// between instances and limiting cumulative expansion work.
func (b *Bundle) PrefabSource(types *world.Types) world.PrefabSource {
	cache := map[uuid.UUID]*world.Scene{}
	remaining := 11000
	return func(id uuid.UUID) (*world.Scene, bool) {
		p := cache[id]
		if p == nil {
			var err error
			p, err = world.ParseScene(b.prefabs[id], types, nil)
			if err != nil {
				return nil, false
			}
			cache[id] = p
		}
		remaining -= max(1, len(p.Entities))
		return p, remaining >= 0
	}
}
