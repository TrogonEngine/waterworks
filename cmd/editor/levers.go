package main

import (
	"os"
	"path/filepath"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/trogon/core/script"
	diag "github.com/trogonengine/trogon/diagnostics"
	"github.com/trogonengine/waterworks/cmd/internal/testscene"
)

func (e *editor) diagnostics() *diag.Plugin {
	return diag.New(diag.Config{Dir: filepath.Join(e.root, ".engine", "reports"), Scripts: &e.monitor, OnRunaway: func() { os.Exit(70) }})
}

type faultLevers struct {
	owner  uuid.UUID
	points [2]vec
}

func (p *play) addLevers(st world.Store) error {
	for _, b := range p.sim.Blocks() {
		if !b.IsLectern() {
			continue
		}
		p.levers = &faultLevers{owner: b.ID}
		for i, sign := range []float32{-1, 1} {
			pos := b.Center.Add(vec{3 * sign, .45, 0})
			p.levers.points[i] = pos
			for part := range 2 {
				e, err := st.Spawn(uuid.UUID{0xda, 0x9b, 0x6e, 14: byte(i), 15: byte(part + 1)})
				if err != nil {
					return err
				}
				raw, err := st.Add(e, world.TransformComponentID)
				if err != nil {
					return err
				}
				tr := world.IdentityTransform()
				tr.Position = pos.Add(vec{0, -.48, 0})
				tr.Scale = vec{.09, .52, .09}
				color := mgl32.Vec4{.18, .21, .24, 1}
				if part == 1 {
					tr.Position = pos
					tr.Scale = vec{.28, .12, .14}
					color = mgl32.Vec4{2, .06, .02, 1}
					if i == 1 {
						color = mgl32.Vec4{.38, .03, 2, 1}
					}
				}
				*raw.(*world.Transform) = tr
				mesh, err := st.Add(e, gfx.MeshInstanceComponentID)
				if err != nil {
					return err
				}
				*mesh.(*gfx.MeshInstance) = gfx.MeshInstance{Mesh: testscene.MeshGUID(testscene.ShapeCube).UUID(), Color: color}
			}
		}
		break
	}
	return nil
}

func (p *play) triggerLever() error {
	for i, pos := range p.levers.points {
		if p.sim.Position().Add(vec{0, 1, 0}).Sub(pos).Len() > 1.3 {
			continue
		}
		if i == 0 {
			return p.sim.StartScript(p.levers.owner, "maps.panic", panicLever)
		}
		return p.sim.StartScript(p.levers.owner, "maps.runaway", runawayLever)
	}
	return nil
}

func panicLever(*script.Ctx) { panic("map room debug lever") }

// Intentional non-yielding script, enabled only by the editor diagnostic flag.
func runawayLever(*script.Ctx) {
	for {
	}
}
