// Command gen bakes the three Waterworks volumes with the CPU path tracer.
// Run from cmd/internal/roomgi with go generate, or go run ./gen -check.
package main

import (
	"bytes"
	"encoding/binary"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/assets/bake/gi"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/core/contracts/world"
	store "github.com/trogonengine/trogon/core/world"
	"github.com/trogonengine/trogon/render/testscene"
	"github.com/trogonengine/waterworks/cmd/internal/roomgi/layout"
	"github.com/trogonengine/waterworks/game/rooms"
	"github.com/trogonengine/waterworks/game/session"
)

type point = mgl32.Vec3

// Stop just inside the walls. The shader clamps at the boundary.
var grids = [...]struct {
	min, max point
	res      [3]int
}{
	{point{-3.8, .16, -3.8}, point{3.8, 2.84, 3.8}, [3]int{8, 4, 8}},
	{point{-2.8, -4.32, -24.1}, point{2.8, 3.28, -4.3}, [3]int{6, 8, 17}},
	{point{-11.8, -4.3, -44.2}, point{11.8, 4.3, -24.6}, [3]int{13, 6, 11}},
}

func main() {
	check := flag.Bool("check", false, "bake again and verify volumes.bin without writing")
	flag.Parse()
	if err := generate(*check); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func generate(check bool) error {
	scene, err := waterworks()
	if err != nil {
		return err
	}
	var data bytes.Buffer
	for i, g := range grids {
		start := time.Now()
		room := *scene
		if i == 1 {
			// No sunlight in the covered stairwell.
			room.Sun = gi.Sun{}
		}
		v, err := gi.Bake(&room, g.min, g.max, g.res, gi.Options{Samples: 512, Bounces: 3, Seed: 0x5741544552})
		if err != nil {
			return err
		}
		res := [3]uint16{uint16(v.Res[0]), uint16(v.Res[1]), uint16(v.Res[2])}
		for _, src := range []any{v.Min, v.Max, res, v.SH} {
			if err := binary.Write(&data, binary.LittleEndian, src); err != nil {
				return err
			}
		}
		n := 0
		for _, valid := range v.Valid {
			if valid >= .5 {
				n++
			}
		}
		fmt.Printf("room %d: %d/%d valid probes before dilation, %s\n", i+1, n, len(v.SH), time.Since(start))
	}
	const path = "volumes.bin"
	if check {
		old, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if !bytes.Equal(data.Bytes(), old) {
			return fmt.Errorf("%s is stale: run go generate ./cmd/internal/roomgi", path)
		}
		return nil
	}
	return os.WriteFile(path, data.Bytes(), 0644)
}

// Trace all three adjoining rooms together so a ray escaping through a
// doorway still sees its neighbours. Switchable and moving lights, gates
// and props remain entirely dynamic.
func waterworks() (*gi.Scene, error) {
	sources, err := rooms.Sources()
	if err != nil {
		return nil, err
	}
	if len(sources.RoomFiles) < 2 || sources.RoomFiles[0] != "sluice.scene" || sources.RoomFiles[1] != "pumps.scene" {
		return nil, fmt.Errorf("unexpected Waterworks room order")
	}
	sources.Scenes = sources.Scenes[:3]
	blocks, err := session.DecodeBlocks(sources)
	if err != nil {
		return nil, err
	}
	rotation, sun := layout.Sun()
	// Match the renderer's uniform fallback when no sky is specified.
	sky := sun.Color.Mul(sun.Ambient)
	s := &gi.Scene{
		Sun: gi.Sun{Direction: rotation.Normalize().Rotate(point{0, 0, -1}), Color: sun.Color},
		Sky: gi.Sky{Zenith: sky, Horizon: sky, Ground: sky},
	}
	cube := testscene.CubeMesh()
	windows := 0
	for _, b := range blocks {
		if b.IsDoor() || b.IsMapGate() || b.IsNorthGate() || b.IsGalleryGate() || b.Seal() >= 0 {
			continue
		}
		color := layout.Stone()
		switch b.Name {
		case "floor":
			color = layout.Trim()
		case "crate", "pump 0", "pump 1", "pump 2":
			color = layout.Green()
		}
		if layout.ClerestoryWall(b) {
			windows++
			layout.Clerestory(b, func(pos, half point, trim bool) {
				mat := layout.Stone()
				if trim {
					mat = layout.Trim()
				}
				box(s, cube, pos, half, b.Rotation, mat)
			}, nil)
			b = layout.LowerWall(b)
		}
		box(s, cube, b.Center, b.Size.Mul(.5), b.Rotation, color)
	}
	if windows != 2 {
		return nil, fmt.Errorf("expected two clerestory walls, found %d", windows)
	}
	layout.Roof(func(pos, half point) { box(s, cube, pos, half, mgl32.QuatIdent(), layout.Stone()) })
	if err := authoredLights(s, sources.Scenes); err != nil {
		return nil, err
	}
	for i := range layout.SluiceLampCount {
		pos, l := layout.SluiceLamp(i)
		light(s, pos, l)
	}
	return s, nil
}

func box(s *gi.Scene, cube *gfx.MeshData, pos, half point, rot mgl32.Quat, color point) {
	first := uint32(len(s.Positions))
	for v := cube.Vertices; len(v) > 0; v = v[cube.Format.Floats():] {
		p := point{v[0] * half[0], v[1] * half[1], v[2] * half[2]}
		s.Positions = append(s.Positions, pos.Add(rot.Rotate(p)))
	}
	for t := cube.Indices; len(t) > 0; t = t[3:] {
		s.Triangles = append(s.Triangles, [3]uint32{first + t[0], first + t[1], first + t[2]})
		s.Albedo = append(s.Albedo, color)
	}
}

func light(s *gi.Scene, pos point, l gfx.SceneLight) {
	s.Lights = append(s.Lights, gi.PointLight{Position: pos, Color: l.Color.Mul(l.Intensity), Range: l.Range})
}

// Resolve parent transforms with the same scene reader as roomview.
func authoredLights(s *gi.Scene, scenes [][]byte) error {
	types := world.NewTypes()
	for _, ct := range append(world.EngineTypes(), world.Define(gfx.DefaultSceneLight())) {
		if err := types.Add(ct); err != nil {
			return err
		}
	}
	for _, raw := range scenes {
		sc, err := world.ParseScene(raw, types, world.SceneMigrations())
		if err != nil {
			return err
		}
		st := store.NewStore(types)
		if _, err := world.Instantiate(st, sc, core.ScenePersist); err != nil {
			return err
		}
		for _, e := range sc.Entities {
			id, _ := st.Lookup(e.ID)
			l, ok := st.Get(id, gfx.SceneLightComponentID).(*gfx.SceneLight)
			if !ok {
				continue
			}
			tr, ok := st.Get(id, world.GlobalTransformComponentID).(*world.GlobalTransform)
			if !ok || l.Type != uint8(gfx.LightPoint) {
				return fmt.Errorf("expected a positioned point light at %s", e.ID)
			}
			light(s, tr.Position, *l)
		}
	}
	return nil
}
