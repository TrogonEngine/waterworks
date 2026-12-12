// Package characters loads the baked Waterworks actors.
package characters

import (
	"embed"
	"fmt"
	"io/fs"
	"slices"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/contracts/assets"
	"github.com/trogonengine/trogon/contracts/gfx"
	"github.com/trogonengine/trogon/plugins/anim"
)

//go:generate go run -C ../internal/characterbake .

//go:embed baked/*.bin
var files embed.FS

type Actor struct {
	Rig         *anim.Rig
	Binding     assets.Binding
	Nodes       []assets.ModelNode
	mesh        gfx.MeshID
	materials   []gfx.MaterialID
	model, skin []mgl32.Mat4
}

// Load uploads a single skinned mesh and resolves its baked material slots.
func Load(r gfx.Renderer, name string) (*Actor, error) {
	if name != "keeper" && name != "tender" {
		return nil, fmt.Errorf("unknown actor %q", name)
	}
	paths, err := fs.Glob(files, "baked/"+name+"-*.bin")
	if err != nil {
		return nil, err
	}
	objects := map[assets.GUID]assets.Asset{}
	var model *assets.Model
	for _, path := range paths {
		b, err := files.ReadFile(path)
		if err != nil {
			return nil, err
		}
		id, obj, err := assets.Decode(b, assets.DefaultLimits())
		if err != nil {
			return nil, err
		}
		objects[id] = obj
		if m, ok := obj.(*assets.Model); ok {
			model = m
		}
	}
	if model == nil || len(model.Bindings) != 1 {
		return nil, fmt.Errorf("%s: expected one skin", name)
	}
	rig, err := anim.FromModel(model, 0)
	if err != nil {
		return nil, err
	}
	binding := model.Bindings[0]
	mesh, ok := objects[model.Nodes[binding.Node].Mesh].(*assets.Mesh)
	if !ok || int(mesh.VertexCount) != len(binding.Vertices) || len(binding.Joints) > gfx.MaxPaletteJoints {
		return nil, fmt.Errorf("%s: invalid mesh binding", name)
	}
	data, err := mesh.MeshData()
	if err != nil {
		return nil, err
	}
	data.Skin = make([]gfx.Influence, len(binding.Vertices))
	for j, v := range binding.Vertices {
		data.Skin[j] = gfx.Influence(v)
	}
	id, err := r.CreateMesh(&data)
	if err != nil {
		return nil, err
	}
	a := &Actor{Rig: rig, Binding: binding, Nodes: model.Nodes, mesh: id, model: make([]mgl32.Mat4, len(rig.Joints)), skin: make([]mgl32.Mat4, len(rig.Joints))}
	for _, sub := range mesh.Submeshes {
		mat, ok := objects[mesh.Materials[sub.Material]].(*assets.Material)
		if !ok {
			a.Close(r)
			return nil, fmt.Errorf("%s: missing material", name)
		}
		d := mat.MaterialDesc(nil)
		mid, err := r.CreateMaterial(&d)
		if err != nil {
			a.Close(r)
			return nil, err
		}
		a.materials = append(a.materials, mid)
	}
	return a, nil
}

func (a *Actor) Close(r gfx.Renderer) {
	for _, id := range a.materials {
		_ = r.DestroyMaterial(id)
	}
	_ = r.DestroyMesh(a.mesh)
}

// Append samples once, sharing the palette across all material slots.
func (a *Actor) Append(p *gfx.FramePacket, c anim.Clock, transform mgl32.Mat4) {
	a.Rig.Pose(c, a.model, a.skin)
	a.appendSkin(p, transform)
}

// AppendPose takes an interpolated model pose from the simulation's rig.
func (a *Actor) AppendPose(p *gfx.FramePacket, pose []mgl32.Mat4, transform mgl32.Mat4) {
	for i, j := range a.Rig.Joints {
		a.skin[i] = pose[i].Mul4(j.InverseBind)
	}
	a.appendSkin(p, transform)
}

func (a *Actor) appendSkin(p *gfx.FramePacket, transform mgl32.Mat4) {
	n := len(p.Palettes)
	p.Palettes = slices.Grow(p.Palettes, 1)[:n+1]
	pal := &p.Palettes[n]
	pal.Count = uint32(len(a.Binding.Joints))
	anim.GatherPalette(&a.Binding, a.skin, pal.Matrices[:])
	for i, mat := range a.materials {
		p.Instances = append(p.Instances, gfx.Instance{Mesh: a.mesh, Palette: uint32(n + 1), Material: mat, Submesh: uint32(i), Transform: transform, Color: mgl32.Vec4{1, 1, 1, 1}})
	}
}
