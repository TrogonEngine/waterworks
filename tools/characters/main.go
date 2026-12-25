// Command characters builds original jointed Waterworks characters.
//
//go:generate go run . -out ../../assets/characters
package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/assets/bake/glbtest"
)

type object = map[string]any
type vec = mgl32.Vec3
type node struct {
	Name        string `json:"name"`
	Translation vec    `json:"translation"`
	Children    []int  `json:"children,omitempty"`
	Mesh        *int   `json:"mesh,omitempty"`
	Skin        *int   `json:"skin,omitempty"`
}
type surface struct {
	pos, norm []vec
	uv        [][2]float32
	joints    [][4]uint16
	weights   [][4]float32
	indices   []uint16
}
type character struct {
	nodes            []node
	rest             []vec
	groups           [5]surface
	segments         int
	bin              []byte
	views, accessors []object
}

func (c *character) joint(name string, parent int, p vec) int {
	index := len(c.nodes)
	local := p
	if parent >= 0 {
		c.nodes[parent].Children = append(c.nodes[parent].Children, index)
		local = p.Sub(c.rest[parent])
	}
	c.nodes = append(c.nodes, node{Name: name, Translation: local})
	c.rest = append(c.rest, p)
	return index
}

// Ellipsoids share poles, preserve hard material boundaries and carry
// their pivot's palette index through normal and tangent generation.
func (c *character) part(j, material int, offset, scale vec) {
	g := &c.groups[material]
	center := c.rest[j].Add(offset)
	add := func(v vec, u, w float32) uint16 {
		g.pos = append(g.pos, center.Add(vec{v[0] * scale[0], v[1] * scale[1], v[2] * scale[2]}))
		n := vec{v[0] / scale[0], v[1] / scale[1], v[2] / scale[2]}
		g.uv = append(g.uv, [2]float32{u, w})
		g.norm = append(g.norm, n.Normalize())
		g.joints = append(g.joints, [4]uint16{uint16(j)})
		g.weights = append(g.weights, [4]float32{1})
		return uint16(len(g.pos) - 1)
	}
	top := add(vec{0, 1, 0}, .5, 0)
	bottom := add(vec{0, -1, 0}, .5, 1)
	n := c.segments
	rings := n/2 - 1
	for y := 1; y <= rings; y++ {
		r, h := math.Sincos(float64(y) * math.Pi / float64(rings+1))
		for i := range n + 1 {
			s, co := math.Sincos(float64(i) * 2 * math.Pi / float64(n))
			add(vec{float32(r * co), float32(h), float32(r * s)}, float32(i)/float32(n), float32(y)/float32(rings+1))
		}
	}
	for i := range n {
		a, b := top+2+uint16(i), top+2+uint16(i+1)
		g.indices = append(g.indices, top, b, a)
		for range rings - 1 {
			p, q := a+uint16(n+1), b+uint16(n+1)
			g.indices = append(g.indices, a, b, p, p, b, q)
			a, b = p, q
		}
		g.indices = append(g.indices, bottom, a, b)
	}
}
func (c *character) access(data any, kind string, count, component int) int {
	for len(c.bin)%4 != 0 {
		c.bin = append(c.bin, 0)
	}
	start := len(c.bin)
	b, err := binary.Append(c.bin, binary.LittleEndian, data)
	if err != nil {
		panic(err)
	}
	c.bin = b
	c.views = append(c.views, object{"buffer": 0, "byteOffset": start, "byteLength": len(c.bin) - start})
	c.accessors = append(c.accessors, object{"bufferView": len(c.views) - 1, "componentType": component, "count": count, "type": kind})
	return len(c.accessors) - 1
}
func (c *character) build(name string, clips []string) []byte {
	var prims, mats, animations []object
	colors := [][4]float32{{.02, .24, .17, 1}, {.015, .042, .058, 1}, {.91, .47, .065, 1}, {.71, .84, .8, 1}, {.18, .32, .33, 1}}
	for i, g := range c.groups {
		if len(g.pos) == 0 {
			continue
		}
		lo, hi := g.pos[0], g.pos[0]
		for _, p := range g.pos {
			for k := range 3 {
				lo[k] = min(lo[k], p[k])
				hi[k] = max(hi[k], p[k])
			}
		}
		n := len(g.pos)
		pos := c.access(g.pos, "VEC3", n, 5126)
		c.accessors[pos]["min"], c.accessors[pos]["max"] = lo, hi
		attrs := object{"POSITION": pos, "TEXCOORD_0": c.access(g.uv, "VEC2", n, 5126), "NORMAL": c.access(g.norm, "VEC3", n, 5126), "JOINTS_0": c.access(g.joints, "VEC4", n, 5123), "WEIGHTS_0": c.access(g.weights, "VEC4", n, 5126)}
		prims = append(prims, object{"attributes": attrs, "indices": c.access(g.indices, "SCALAR", len(g.indices), 5123), "material": len(mats)})
		metal := [...]float32{0, 0, .96, 0, .92}[i]
		rough := [...]float32{.33, .89, .24, .085, .49}[i]
		mats = append(mats, object{"name": []string{"enamel", "rubber", "brass", "glass", "steel"}[i],
			"pbrMetallicRoughness": object{"baseColorFactor": colors[i], "metallicFactor": metal, "roughnessFactor": rough,
				"baseColorTexture": object{"index": 0}, "metallicRoughnessTexture": object{"index": 1}}})
	}
	var bind []mgl32.Mat4
	var joints []int
	for i, p := range c.rest {
		joints = append(joints, i)
		bind = append(bind, mgl32.Translate3D(-p[0], -p[1], -p[2]))
	}
	skin := object{"joints": joints, "skeleton": 0, "inverseBindMatrices": c.access(bind, "MAT4", len(bind), 5126)}
	for _, clip := range clips {
		animations = append(animations, c.clip(clip))
	}
	zero := 0
	c.nodes = append(c.nodes, node{Name: name, Mesh: &zero, Skin: &zero})
	var images, textures []object
	for k := range 2 {
		img := image.NewNRGBA(image.Rect(0, 0, 128, 128))
		for y := range 128 {
			for x := range 128 {
				// Wrap the brushed finish and thin inset trim around the UV seam.
				speck := uint8((x*9871 ^ y*1117 ^ x*y*179) % 13)
				v := uint8(255) - speck
				if y == 35 || y == 93 {
					v = 165
				}
				if y == 38 || y == 90 {
					v = 213
				}
				ink := color.NRGBA{v, v, v, 255}
				if k == 1 {
					ink = color.NRGBA{255, 206 + uint8(y*13%23) + speck*2, 255, 255}
				}
				img.SetNRGBA(x, y, ink)
			}
		}
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			panic(err)
		}
		for len(c.bin)%4 != 0 {
			c.bin = append(c.bin, 0)
		}
		images = append(images, object{"mimeType": "image/png", "bufferView": len(c.views)})
		textures = append(textures, object{"source": k})
		c.views = append(c.views, object{"buffer": 0, "byteOffset": len(c.bin), "byteLength": buf.Len()})
		c.bin = append(c.bin, buf.Bytes()...)
	}
	doc := object{"images": images, "textures": textures, "asset": object{"version": "2.0", "generator": "God3 Waterworks"}, "scene": 0, "scenes": []object{{"name": name, "nodes": []int{0, len(joints)}}}, "nodes": c.nodes, "meshes": []object{{"name": name, "primitives": prims}}, "materials": mats, "animations": animations, "skins": []object{skin}, "buffers": []object{{"byteLength": len(c.bin)}}, "bufferViews": c.views, "accessors": c.accessors}
	js, err := json.Marshal(doc)
	if err != nil {
		panic(err)
	}
	return glbtest.GLB(js, c.bin)
}
func main() {
	out := flag.String("out", "assets/characters", "character root")
	flag.Parse()
	for _, name := range []string{"keeper", "tender"} {
		c := &character{segments: 16}
		clips := []string{"idle", "walk", "run", "fall", "land", "idle_carry", "walk_carry", "run_carry", "fall_carry", "land_carry", "pick_up", "put_down", "insert", "pull_lever", "turn_valve", "turn_switch", "read", "talk"}
		if name == "keeper" {
			c.keeper()
		} else {
			c.segments = 14
			c.tender()
			clips = []string{"dormant", "wake", "awake_idle", "walk", "inspect", "talk", "give", "chirp"}
		}
		data := c.build(name, clips)
		if err := os.WriteFile(filepath.Join(*out, name, name+".glb"), data, 0644); err != nil {
			panic(err)
		}
		triangles := 0
		for _, g := range c.groups {
			triangles += len(g.indices) / 3
		}
		fmt.Printf("%s: %d joints, %d triangles, %d clips\n", name, len(c.rest), triangles, len(clips))
	}
}
