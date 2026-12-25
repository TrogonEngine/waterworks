package main

import (
	"maps"
	"math"
	"slices"
	"strings"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/assets"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/waterworks/cmd/internal/testscene"
)

type vec = mgl32.Vec3

const fov = .94

func (e *editor) buildPreview() error {
	v, _ := world.StoreOf(e.view)
	cam, c, err := e.addProxy(testscene.EntityID(1), gfx.CameraComponentID)
	if err != nil {
		return err
	}
	e.camera = cam
	*c.(*gfx.Camera) = gfx.Camera{FovY: fov, Near: .05, Clear: mgl32.Vec4{.0085, .0115, .02, 1}}
	sun, c, err := e.addProxy(testscene.EntityID(2), gfx.SunComponentID)
	if err != nil {
		return err
	}
	v.Get(sun, world.TransformComponentID).(*world.Transform).Rotation = mgl32.QuatBetweenVectors(vec{0, 0, -1}, vec{-.5, -1, -.6}.Normalize())
	*c.(*gfx.Sun) = gfx.Sun{Color: vec{1, .95, .9}, Ambient: .55, Shadows: true, ShadowDistance: 40}
	return e.syncRows(nil)
}
func (e *editor) addProxy(id uuid.UUID, ct core.ComponentID) (world.Entity, any, error) {
	v, _ := world.StoreOf(e.view)
	ent, err := v.Spawn(id)
	if err != nil {
		return ent, nil, err
	}
	if _, err := v.Add(ent, world.TransformComponentID); err != nil {
		return ent, nil, err
	}
	c, err := v.Add(ent, ct)
	return ent, c, err
}

// Keep existing proxies and visibility while applying structural edits.
func (e *editor) syncRows(selection map[uuid.UUID]uuid.UUID) error {
	s, _ := world.StoreOf(e.doc.World())
	v, _ := world.StoreOf(e.view)
	var focus uuid.UUID
	if len(e.rows) > 0 {
		focus = e.rows[e.selected].id
	}
	if len(selection) > 0 {
		next := selection[focus]
		if next == (uuid.UUID{}) {
			for _, id := range selection {
				if next == (uuid.UUID{}) || id.Compare(next) < 0 {
					next = id
				}
			}
		}
		focus = next
	}
	changed := e.doc.HierarchyEvents()
	if len(e.rows) == 0 || changed == nil {
		// Initial view or explicit resync after direct store writes.
		changed = make(map[uuid.UUID]bool, s.Len())
		for i := range s.Len() {
			changed[s.ID(s.At(i))] = true
		}
		for _, r := range e.rows {
			changed[r.id] = true
		}
	}
	if err := e.patchRows(s, v, changed); err != nil {
		return err
	}
	if len(e.rows) == 0 {
		e.clearSelection()
		return nil
	}

	e.selected = 0
	e.extra = make(map[uuid.UUID]bool, len(selection))
	for _, id := range selection {
		if id != focus {
			e.extra[id] = true
		}
	}
	for i, r := range e.rows {
		if r.id == focus {
			e.selected = i
			break
		}
	}
	e.anchor = e.selected
	e.reveal()
	return nil
}

// frame fits the row's selection box to its mesh.
func (r *entry) frame(bounds assets.AABB) {
	r.center = vec(bounds.Min).Add(bounds.Max).Mul(.5)
	r.half = vec(bounds.Max).Sub(bounds.Min).Mul(.5)
}

func (e *editor) patchRows(s, v world.Store, changed map[uuid.UUID]bool) error {
	previous := detachRows(&e.rows, changed)
	for id, r := range previous {
		obj, ok := s.Lookup(id)
		if (!ok || !s.Has(obj, world.TransformComponentID)) && (r.mesh || r.light) {
			if err := v.Destroy(r.proxy); err != nil {
				return err
			}
		}
	}
	updates := make([]entry, 0, len(changed))
	for _, id := range slices.SortedFunc(maps.Keys(changed), uuid.UUID.Compare) {
		obj, ok := s.Lookup(id)
		if !ok || !s.Has(obj, world.TransformComponentID) {
			continue
		}
		r := describeRow(s, obj)
		old := previous[id]
		// An external merge can change the set of drawable components
		// without changing the ID. Rebuild the proxy if its shape changed.
		if old.mesh != r.mesh && (old.mesh || old.light) {
			if err := v.Destroy(old.proxy); err != nil {
				return err
			}
			old.light = false
			old.proxy = world.Entity{}
		}
		r.hidden, r.light, r.proxy = old.hidden, old.light, old.proxy
		if r.mesh {
			id := s.Get(obj, gfx.MeshInstanceComponentID).(*gfx.MeshInstance).Mesh
			if bounds, ok := e.meshes.resolve(id); ok && !r.bottle {
				r.shape = id
				r.imported = true
				r.frame(bounds)
			}
			if !old.mesh {
				proxy, mesh, err := e.addProxy(r.id, gfx.MeshInstanceComponentID)
				if err != nil {
					return err
				}
				r.proxy = proxy
				*mesh.(*gfx.MeshInstance) = gfx.MeshInstance{Mesh: r.shape}
			}
		}

		updates = append(updates, r)
	}
	e.rows = mergeRows(e.rows, updates)
	return nil
}

func (e *editor) clearSelection() {
	e.selected, e.anchor, e.inspectorFirst, e.scroll = 0, 0, 0, 0
	e.extra, e.rowDrag, e.pendingPick = nil, nil, nil
	e.number, e.fields = nil, nil
	e.cycle, e.drag, e.box = pickCycle{}, nil, nil
}

func (e *editor) refresh() {
	e.layer = nil
	e.refreshed = e.doc.Revision()
	st, _ := world.StoreOf(e.doc.World())
	v, _ := world.StoreOf(e.view)
	if changed := e.doc.HierarchyEvents(); len(changed) > 0 {
		var focus, anchor uuid.UUID
		if len(e.rows) > 0 {
			focus, anchor = e.rows[e.selected].id, e.rows[e.anchor].id
		}
		if err := e.patchRows(st, v, changed); err != nil {
			e.status = err.Error()
			return
		}
		e.selected, e.anchor = 0, 0
		for id := range e.extra {
			obj, ok := st.Lookup(id)
			if !ok || !st.Has(obj, world.TransformComponentID) {
				delete(e.extra, id)
			}
		}
		for i, r := range e.rows {
			if r.id == focus {
				e.selected = i
			}
			if r.id == anchor {
				e.anchor = i
			}
		}
		if len(e.rows) == 0 {
			e.clearSelection()
		} else {
			delete(e.extra, e.rows[e.selected].id)
			e.reveal()
		}
	}
	e.poseCamera(v)
	for i, r := range e.rows {
		obj, ok := st.Lookup(r.id)
		if !ok {
			continue
		}
		if l, has := st.Get(obj, gfx.SceneLightComponentID).(*gfx.SceneLight); has || r.light {
			if err := e.previewLight(v, st, &e.rows[i], obj, l); err != nil {
				e.status = err.Error()
			}
		}
		if !r.mesh {
			continue
		}
		g := st.Get(obj, world.GlobalTransformComponentID).(*world.GlobalTransform)
		tr := v.Get(r.proxy, world.TransformComponentID).(*world.Transform)
		tr.Position, tr.Scale, tr.Rotation = g.Position, g.Scale.Mul(.5), g.Rotation
		if r.imported {
			tr.Scale = g.Scale
		}
		mesh := v.Get(r.proxy, gfx.MeshInstanceComponentID).(*gfx.MeshInstance)
		mesh.Mesh = r.shape
		if r.hidden {
			mesh.Mesh = uuid.UUID{}
			continue
		}
		mesh.Color = mgl32.Vec4{.62, .66, .63, 1}
		if r.bottle {
			tr.Scale = vec{.068 * g.Scale[0], .115 * g.Scale[1], .068 * g.Scale[2]}
			mesh.Color = st.Get(obj, gfx.MeshInstanceComponentID).(*gfx.MeshInstance).Color
			if e.marked(i) {
				tr.Scale = tr.Scale.Mul(1.16)
			}
			continue
		}
		if len(e.materials) > 0 {
			id := st.Get(obj, gfx.MeshInstanceComponentID).(*gfx.MeshInstance).Material
			if tint, ok := e.materials[id]; ok {
				mesh.Color = tint
				continue
			}
		}
		if r.name == "door north" {
			mesh.Color = mgl32.Vec4{.035, .25, .21, 1}
		}
		if r.name == "floor" {
			mesh.Color = mgl32.Vec4{.17, .27, .31, 1}
		}
		if e.marked(i) {
			mesh.Color = mgl32.Vec4{.08, .75, .56, 1}
		}
	}
	v.Touch()
	v.Propagate()
}

func (e *editor) viewportRay(x, y float32) (vec, vec) {
	v, _ := world.StoreOf(e.view)
	cam := v.Get(e.camera, world.TransformComponentID).(*world.Transform)
	cx, cy, focal := e.projection()
	ray := cam.Rotation.Rotate(vec{(x - cx) / focal, (cy - y) / focal, -1})
	return cam.Position, ray
}

// pick casts against oriented bounds. Alpha-tested meshes need the ID attachment.
func (e *editor) pick(x, y float32) bool {
	origin, ray := e.viewportRay(x, y)
	v, _ := world.StoreOf(e.view)
	st, _ := world.StoreOf(e.doc.World())
	best := float32(math.MaxFloat32)
	for i, r := range e.rows {
		if !r.mesh || !selectable(st, r) {
			continue
		}
		tr := v.Get(r.proxy, world.TransformComponentID).(*world.Transform)
		inv := tr.Rotation.Conjugate()
		pos, extent := inv.Rotate(origin.Sub(tr.Position)), tr.Scale
		if r.imported {
			for k := range 3 {
				pos[k] -= r.center[k] * tr.Scale[k]
				extent[k] *= r.half[k]
			}
		}
		if t, hit := rayBox(pos, inv.Rotate(ray), extent); hit && t < best {
			best, e.selected = t, i
		}
	}
	return best < float32(math.MaxFloat32)
}
func rayBox(pos, dir, extent vec) (float32, bool) {
	near, far := float32(0), float32(math.MaxFloat32)
	for i, h := range extent {
		if h < 0 {
			h = -h
		}
		if dir[i] == 0 {
			if pos[i] < -h || pos[i] > h {
				return 0, false
			}
			continue
		}
		a, b := (-h-pos[i])/dir[i], (h-pos[i])/dir[i]
		near = max(near, min(a, b))
		far = min(far, max(a, b))
		if near > far {
			return 0, false
		}
	}
	return near, true
}

// The base bottle has no numbered name until the shelf overrides it.
var bottleRoot = uuid.MustParse("f2994293-a620-5cda-95fa-c73312aec399")

func (e *editor) frameBottle() {
	if len(e.rows) != 1 || e.rows[0].id != bottleRoot {
		return
	}
	st, _ := world.StoreOf(e.doc.World())
	obj, _ := st.Lookup(bottleRoot)
	e.focus = st.Get(obj, world.GlobalTransformComponentID).(*world.GlobalTransform).Position.Sub(vec{0, .85, 0})
	e.beforeBottle, e.distance = e.distance, 2
}

func describeRow(s world.Store, obj world.Entity) entry {
	r := entry{id: s.ID(obj), name: s.ID(obj).String()[:8]}
	if n, ok := s.Get(obj, world.NameComponentID).(*world.Name); ok {
		r.name = n.Text.String()
	}
	if s.Has(obj, gfx.MeshInstanceComponentID) {
		r.mesh = true
		shape := testscene.ShapeCube
		if r.id == bottleRoot || strings.HasPrefix(r.name, "bottle ") {
			r.bottle = true
			shape = testscene.ShapeBottle
			row := obj
			for depth := range 2 {
				parent, ok := s.Get(row, world.ParentComponentID).(*world.Parent)
				if !ok {
					break
				}
				r.labelParents[depth] = parent.Entity
				row, ok = s.Lookup(parent.Entity)
				if !ok {
					break
				}
				if n, ok := s.Get(row, world.NameComponentID).(*world.Name); ok {
					r.name = strings.TrimPrefix(strings.TrimPrefix(n.Text.String(), "shelf "), "rack ") + "/" + r.name
				}
			}
		}
		r.shape = testscene.MeshGUID(shape).UUID()
	}
	return r
}
func compareRows(a, b entry) int {
	if n := strings.Compare(a.name, b.name); n != 0 {
		return n
	}
	return a.id.Compare(b.id)
}
