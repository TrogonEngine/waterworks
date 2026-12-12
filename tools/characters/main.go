// Command characters builds original jointed Waterworks greyboxes.
//
//go:generate go run . -out ../../assets/characters
package main

import (
	"encoding/binary"
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"os"
	"path/filepath"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/plugins/assets/bake/glbtest"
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
	add := func(v vec) uint16 {
		g.pos = append(g.pos, center.Add(vec{v[0] * scale[0], v[1] * scale[1], v[2] * scale[2]}))
		n := vec{v[0] / scale[0], v[1] / scale[1], v[2] / scale[2]}
		g.norm = append(g.norm, n.Normalize())
		g.joints = append(g.joints, [4]uint16{uint16(j)})
		g.weights = append(g.weights, [4]float32{1})
		return uint16(len(g.pos) - 1)
	}
	top := add(vec{0, 1, 0})
	bottom := add(vec{0, -1, 0})
	n := c.segments
	rings := n/2 - 1
	for y := 1; y <= rings; y++ {
		r, h := math.Sincos(float64(y) * math.Pi / float64(rings+1))
		for i := range n {
			s, co := math.Sincos(float64(i) * 2 * math.Pi / float64(n))
			add(vec{float32(r * co), float32(h), float32(r * s)})
		}
	}
	for i := range n {
		a, b := top+2+uint16(i), top+2+uint16((i+1)%n)
		g.indices = append(g.indices, top, b, a)
		for range rings - 1 {
			p, q := a+uint16(n), b+uint16(n)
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
		attrs := object{"POSITION": pos, "NORMAL": c.access(g.norm, "VEC3", n, 5126), "JOINTS_0": c.access(g.joints, "VEC4", n, 5123), "WEIGHTS_0": c.access(g.weights, "VEC4", n, 5126)}
		prims = append(prims, object{"attributes": attrs, "indices": c.access(g.indices, "SCALAR", len(g.indices), 5123), "material": len(mats)})
		metal := float32(.05)
		if i == 2 || i == 4 {
			metal = .68
		}
		mats = append(mats, object{"name": []string{"enamel", "rubber", "brass", "glass", "steel"}[i], "pbrMetallicRoughness": object{"baseColorFactor": colors[i], "metallicFactor": metal, "roughnessFactor": .42}})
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
	doc := object{"asset": object{"version": "2.0", "generator": "God3 Waterworks"}, "scene": 0, "scenes": []object{{"name": name, "nodes": []int{0, len(joints)}}}, "nodes": c.nodes, "meshes": []object{{"name": name, "primitives": prims}}, "materials": mats, "animations": animations, "skins": []object{skin}, "buffers": []object{{"byteLength": len(c.bin)}}, "bufferViews": c.views, "accessors": c.accessors}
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
