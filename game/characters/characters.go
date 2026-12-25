// Package characters loads the baked Waterworks actors from the game's
// embedded pak (game/content).
package characters

import (
	"fmt"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/animation"
	"github.com/trogonengine/trogon/assets/pak"
	"github.com/trogonengine/trogon/core/contracts/assets"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/waterworks/game/content"
)

// modelGUID returns an actor's model GUID: the GUID in its source's .meta
// file under assets/characters.
func modelGUID(name string) (assets.GUID, bool) {
	switch name {
	case "keeper":
		return assets.MustParseGUID("4c949a24-9da1-5350-8bc0-ad4fcf84e211"), true
	case "tender":
		return assets.MustParseGUID("f9c623fc-0e8d-5647-9bd2-641d94d41a7e"), true
	}
	return assets.GUID{}, false
}

// decode reads and decodes the baked asset g from the pak.
func decode(p *pak.Reader, g assets.GUID) (assets.Asset, []byte, error) {
	b, err := p.Read(g)
	if err != nil {
		return nil, nil, err
	}
	_, obj, err := assets.Decode(b, assets.DefaultLimits())
	return obj, b, err
}

// model opens the pak and decodes the named actor's model.
func model(name string) (*pak.Reader, *assets.Model, []byte, error) {
	g, ok := modelGUID(name)
	if !ok {
		return nil, nil, nil, fmt.Errorf("unknown actor %q", name)
	}
	p, err := content.Open()
	if err != nil {
		return nil, nil, nil, err
	}
	obj, b, err := decode(p, g)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("%s: %w", name, err)
	}
	m, ok := obj.(*assets.Model)
	if !ok {
		return nil, nil, nil, fmt.Errorf("%s: expected a model", name)
	}
	return p, m, b, nil
}

type Actor struct {
	Rig         *anim.Rig
	Binding     assets.Binding
	Nodes       []assets.ModelNode
	mesh        gfx.MeshID
	materials   []gfx.MaterialID
	textures    map[assets.GUID]gfx.TextureID
	model, skin []mgl32.Mat4
}

// Load uploads a single skinned mesh and resolves its baked material slots.
func Load(r gfx.Renderer, name string) (*Actor, error) {
	p, model, _, err := model(name)
	if err != nil {
		return nil, err
	}
	if len(model.Bindings) != 1 {
		return nil, fmt.Errorf("%s: expected one skin", name)
	}
	rig, err := anim.FromModel(model, 0)
	if err != nil {
		return nil, err
	}
	binding := model.Bindings[0]
	if int(binding.Node) >= len(model.Nodes) {
		return nil, fmt.Errorf("%s: invalid mesh binding", name)
	}
	obj, _, err := decode(p, model.Nodes[binding.Node].Mesh)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	mesh, ok := obj.(*assets.Mesh)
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
	a := &Actor{textures: make(map[assets.GUID]gfx.TextureID), Rig: rig, Binding: binding, Nodes: model.Nodes, mesh: id, model: make([]mgl32.Mat4, len(rig.Joints)), skin: make([]mgl32.Mat4, len(rig.Joints))}
	for _, sub := range mesh.Submeshes {
		var mat *assets.Material
		if int(sub.Material) < len(mesh.Materials) {
			if obj, _, err := decode(p, mesh.Materials[sub.Material]); err == nil {
				mat, _ = obj.(*assets.Material)
			}
		}
		if mat == nil {
			a.Close(r)
			return nil, fmt.Errorf("%s: missing material", name)
		}
		for _, guid := range mat.Dependencies() {
			if a.textures[guid] != 0 {
				continue
			}
			o, _, err := decode(p, guid)
			if err != nil {
				a.Close(r)
				return nil, err
			}
			tex, ok := o.(*assets.Texture)
			if !ok {
				a.Close(r)
				return nil, fmt.Errorf("%s: expected texture %s", name, guid)
			}
			data := tex.TextureData()
			id, err := r.UploadTexture(&data)
			if err != nil {
				a.Close(r)
				return nil, err
			}
			a.textures[guid] = id
		}
		d := mat.MaterialDesc(func(g assets.GUID) gfx.TextureID { return a.textures[g] })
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
	for _, id := range a.textures {
		_ = r.DestroyTexture(id)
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
	palette, joints := p.AddPalette(len(a.Binding.Joints))
	anim.GatherPalette(&a.Binding, a.skin, joints)
	for i, mat := range a.materials {
		p.Instances = append(p.Instances, gfx.Instance{Mesh: a.mesh, Palette: palette, Material: mat, Submesh: uint32(i), Transform: transform, Color: mgl32.Vec4{1, 1, 1, 1}})
	}
}
