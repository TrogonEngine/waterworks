package main

import (
	"cmp"
	"context"
	"encoding/binary"
	"math"
	"slices"
	"uuid"

	"github.com/trogonengine/trogon/core/contracts/assets"
	"github.com/trogonengine/trogon/core/contracts/ui"
	"github.com/trogonengine/trogon/core/contracts/world"
)

const (
	outlineDirections = 96      // support points per mesh, at most
	outlineVertices   = 1 << 16 // vertices sampled of a larger mesh
	outlineNear       = .05     // the viewport camera's near plane
)

// halos projects the agents' marks with the viewport's camera, like the
// markers and handles.
func (e *editor) halos() []ui.Halo {
	if len(e.agents.marks) == 0 || e.play != nil || e.view == nil {
		return nil
	}
	wanted := map[uuid.UUID]*entry{}
	for _, m := range e.agents.marks {
		wanted[m.entity] = nil
		for _, id := range m.parts {
			wanted[id] = nil
		}
	}
	for i := range e.rows {
		if _, ok := wanted[e.rows[i].id]; ok {
			wanted[e.rows[i].id] = &e.rows[i]
		}
	}
	st, _ := world.StoreOf(e.doc.World())
	v, _ := world.StoreOf(e.view)
	cam := v.Get(e.camera, world.TransformComponentID).(*world.Transform)
	inv := cam.Rotation.Conjugate()
	cx, cy, focal := e.projection()
	project := func(p vec) [2]float64 {
		return [2]float64{float64(cx - p[0]*focal/p[2]), float64(cy + p[1]*focal/p[2])}
	}
	var out []ui.Halo
	for _, m := range e.agents.marks {
		row := wanted[m.entity]
		if row == nil || row.hidden {
			continue
		}
		var flat [][2]float64
		for _, id := range m.parts {
			r := wanted[id]
			if r == nil || r.hidden || !r.mesh {
				continue
			}
			tr := v.Get(r.proxy, world.TransformComponentID).(*world.Transform)
			points := e.outline(r)
			seen := make([]vec, len(points))
			for i, p := range points {
				at := vec{p[0] * tr.Scale[0], p[1] * tr.Scale[1], p[2] * tr.Scale[2]}
				seen[i] = inv.Rotate(tr.Rotation.Rotate(at).Add(tr.Position).Sub(cam.Position))
			}
			for _, p := range cutNear(seen) {
				flat = append(flat, project(p))
			}
		}
		if len(m.parts) == 0 {
			// Nothing to outline: ring the pivot.
			ent, ok := st.Lookup(m.entity)
			if !ok {
				continue
			}
			p := inv.Rotate(st.Get(ent, world.GlobalTransformComponentID).(*world.GlobalTransform).Position.Sub(cam.Position))
			if p[2] >= -outlineNear {
				continue
			}
			at := project(p)
			for i := range 8 {
				s, c := math.Sincos(float64(i) * math.Pi / 4)
				flat = append(flat, [2]float64{at[0] + 18*c, at[1] + 18*s})
			}
		}
		if hull := convexHull(flat); len(hull) > 0 {
			out = append(out, ui.Halo{Outline: hull, Label: m.label, Agent: m.agent, Strong: m.strong})
		}
	}
	return out
}

// cutNear keeps the part of the convex hull of points, in camera space,
// in front of the near plane.
func cutNear(points []vec) []vec {
	var front, behind []vec
	for _, p := range points {
		if p[2] <= -outlineNear {
			front = append(front, p)
		} else {
			behind = append(behind, p)
		}
	}
	n := len(front)
	for _, b := range behind {
		for _, f := range front[:n] {
			t := (-outlineNear - f[2]) / (b[2] - f[2])
			p := f.Add(b.Sub(f).Mul(t))
			p[2] = -outlineNear
			front = append(front, p)
		}
	}
	return front
}

// convexHull returns the hull of points in order (Andrew's monotone
// chain). It drops points that are not finite.
func convexHull(points [][2]float64) [][2]float32 {
	points = slices.DeleteFunc(points, func(p [2]float64) bool { return math.IsNaN(p[0]-p[0]) || math.IsNaN(p[1]-p[1]) })
	slices.SortFunc(points, func(a, b [2]float64) int { return cmp.Or(cmp.Compare(a[0], b[0]), cmp.Compare(a[1], b[1])) })
	points = slices.Compact(points)
	if len(points) == 0 {
		return nil
	}
	var hull [][2]float64
	half := func(floor int, p [2]float64) {
		for len(hull) >= floor+2 {
			a, b := hull[len(hull)-2], hull[len(hull)-1]
			if (b[0]-a[0])*(p[1]-a[1])-(b[1]-a[1])*(p[0]-a[0]) > 0 {
				break
			}
			hull = hull[:len(hull)-1]
		}
		hull = append(hull, p)
	}
	for _, p := range points {
		half(0, p)
	}
	if len(points) > 1 {
		floor := len(hull) - 1
		for _, p := range slices.Backward(points[:len(points)-1]) {
			half(floor, p)
		}
		hull = hull[:len(hull)-1]
	}
	out := make([][2]float32, len(hull))
	for i, p := range hull {
		out[i] = [2]float32{float32(p[0]), float32(p[1])}
	}
	return out
}

// outline returns points of r's mesh whose hull is close to the mesh's, in
// the space its proxy scales: the bounds' corners if the mesh is unknown.
func (e *editor) outline(r *entry) []vec {
	if points, ok := e.agents.outlines[r.shape]; ok {
		return points
	}
	points := e.meshOutline(r.shape)
	if points == nil {
		center, half := vec{}, vec{1, 1, 1}
		if r.imported {
			center, half = r.center, r.half
		}
		for i := range 8 {
			p := center
			for k := range 3 {
				p[k] += half[k] * float32(2*(i>>k&1)-1)
			}
			points = append(points, p)
		}
	}
	if e.agents.outlines == nil {
		e.agents.outlines = map[uuid.UUID][]vec{}
	}
	e.agents.outlines[r.shape] = points
	return points
}

func (e *editor) meshOutline(id uuid.UUID) []vec {
	if e.meshes == nil || e.meshes.source == nil {
		return nil
	}
	data, err := e.meshes.source.Open(context.Background(), assets.GUID(id))
	if err != nil {
		return nil
	}
	_, mesh, err := assets.DecodeMesh(data, assets.DefaultLimits())
	if err != nil {
		return nil
	}
	return supportPoints(mesh)
}

// supportPoints returns the vertices of m furthest out in directions
// spread over the sphere, or nil if it has none.
func supportPoints(m *assets.Mesh) []vec {
	stride := int(m.Layout.Stride())
	offset, ok := m.Layout.Offset(assets.AttrPosition)
	n := int(m.VertexCount)
	if !ok || n == 0 || len(m.Vertices) < n*stride {
		return nil
	}
	var dirs, best [outlineDirections]vec
	var reach [outlineDirections]float32
	for i := range dirs {
		y := 1 - (2*float64(i)+1)/outlineDirections
		s, c := math.Sincos(float64(i) * math.Pi * (3 - math.Sqrt(5)))
		ring := math.Sqrt(1 - y*y)
		dirs[i] = vec{float32(ring * c), float32(y), float32(ring * s)}
		reach[i] = -math.MaxFloat32
	}
	for i := 0; i < n; i += 1 + (n-1)/outlineVertices {
		var p vec
		for k := range p {
			p[k] = math.Float32frombits(binary.LittleEndian.Uint32(m.Vertices[i*stride+int(offset)+4*k:]))
		}
		for k, d := range dirs {
			if far := p.Dot(d); far > reach[k] {
				reach[k], best[k] = far, p
			}
		}
	}
	var out []vec
	for _, p := range best {
		if !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out
}
