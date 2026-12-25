//go:build agentapi

package integration_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"testing"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/agent"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/waterworks/cmd/internal/roomview"
)

func rack(i int) agent.BatchCommand {
	return agent.BatchCommand{Op: agent.OpInstance, Entity: id(100 + i), Parent: id(10 + i), Prefab: uuid.MustParse("dff5a336-7556-5bc6-8ce8-e7e4de49fb25"),
		Overrides: []agent.FieldOverride{{Entity: uuid.MustParse("634b781d-8a1a-57e5-aa7e-4040c0d63dc1"), Component: "world.transform", Field: "position", Value: raw([3]float32{17.2 + float32(i)*2, -4.5, -34.4})}}}
}
func TestAgentInstance(t *testing.T) {
	t.Run("refgame.r5.build", func(t *testing.T) {
		app, api := startWithAssets(t, "../../../game/rooms", agent.Limits{})
		c := connect(t, api)
		var guide agent.GuideResult
		c.ok(agent.MethodHelpGuide, agent.GuideParams{}, &guide)
		for _, part := range []string{"commands per batch", "created entities per batch", "created entities per minute"} {
			if !strings.Contains(guide.Text, part) {
				t.Fatal(part)
			}
		}
		c.ok(agent.MethodSessionOpen, agent.OpenParams{AgentID: "a", Token: token, APIVersion: agent.APIVersion}, nil)
		var schema agent.SchemaResult
		c.ok(agent.MethodSchemaCommands, struct{}{}, &schema)
		if !json.Valid(schema.Schema) || !bytes.Contains(schema.Schema, []byte(`"instance"`)) {
			t.Fatal("missing instance schema")
		}
		const w = "edit:store"
		c.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: w}, nil)
		prm := agent.BatchParams{World: w, Label: "Build sample store", IdempotencyKey: "racks", Commands: []agent.BatchCommand{{Op: agent.OpSpawn, Entity: id(1), Name: "store"}}}
		for i := range 12 {
			prm.Commands = append(prm.Commands, agent.BatchCommand{Op: agent.OpSpawn, Entity: id(10 + i), Parent: id(1), Name: fmt.Sprintf("aisle %d", i+1)}, rack(i))
		}
		var res agent.BatchResult
		c.ok(agent.MethodCmdBatch, prm, &res)
		if res.Spawned != 9145 {
			t.Fatal(res.Spawned)
		}
		c.ok(agent.MethodCmdBatch, prm, &res)
		if !res.Replayed {
			t.Fatal("retry")
		}
		inStore(t, app, w, func(s world.Store) {
			if s.Len() != 9145 {
				t.Fatal(s.Len())
			}
			for i := range 12 {
				e, ok := s.Lookup(id(100 + i))
				if !ok || s.Get(e, world.ParentComponentID).(*world.Parent).Entity != id(10+i) || s.Get(e, world.TransformComponentID).(*world.Transform).Position[0] != 17.2+float32(i)*2 {
					t.Fatal("bad instance root", i)
				}
			}
		})

		// The tender's code names aisle 7, shelf 3, bottle 47. Its screen
		// box in viewport.describe holds the bottle, and its entity leads
		// through world.parent to rack 7's instance root.
		var bottle uuid.UUID
		var centre mgl32.Vec3
		var place world.GlobalTransform
		inStore(t, app, w, func(s world.Store) {
			name := func(e world.Entity) string {
				n, _ := s.Get(e, world.NameComponentID).(*world.Name)
				if n == nil {
					return ""
				}
				return n.Text.String()
			}
			parent := func(e world.Entity) (world.Entity, bool) {
				p, _ := s.Get(e, world.ParentComponentID).(*world.Parent)
				if p == nil {
					return e, false
				}
				return s.Lookup(p.Entity)
			}
			s.Each([]core.ComponentID{world.NameComponentID}, func(e world.Entity) bool {
				if name(e) != "bottle 47" {
					return true
				}
				shelf, ok := parent(e)
				if !ok || name(shelf) != "shelf 03" {
					return true
				}
				for r, ok := parent(shelf); ok; r, ok = parent(r) {
					if s.ID(r) == id(106) {
						g, _ := world.WorldTransform(s, e)
						bottle, centre, place = s.ID(e), g.Position, g
						return false
					}
				}
				return true
			})
		})
		if bottle == (uuid.UUID{}) {
			t.Fatal("no bottle 47 on shelf 3 under rack 7")
		}
		// From the aisle, 2.3 m along it. A bottle is boxed by the envelope
		// of the store's bottle shapes (roomview.BottleBounds).
		eye := centre.Add(mgl32.Vec3{-1.1, .5, 2})
		cam := agent.Camera{Eye: eye, Target: centre, Up: [3]float32{0, 1, 0}, FovY: .98, Near: .1}
		var d agent.DescribeResult
		c.ok(agent.MethodViewportDescribe, agent.ViewportParams{World: w, Camera: &cam, Width: 1280, Height: 720}, &d)
		var box *agent.ScreenBox
		for i := range d.Visible {
			if d.Visible[i].Entity == bottle {
				box = &d.Visible[i]
			}
		}
		if box == nil {
			t.Fatalf("viewport.describe does not list the sample among %d boxes", len(d.Visible))
		}
		// Project the bottle's world box independently: the listed box
		// must be that one, a few dozen pixels about the screen centre.
		lo, hi := roomview.BottleBounds()
		wlo := mgl32.Vec3{math.MaxFloat32, math.MaxFloat32, math.MaxFloat32}
		whi := wlo.Mul(-1)
		for i := range 8 {
			var p mgl32.Vec3
			for a := range 3 {
				p[a] = [2][3]float32{lo, hi}[i>>a&1][a] * place.Scale[a]
			}
			p = place.Rotation.Rotate(p).Add(place.Position)
			for a := range 3 {
				wlo[a], whi[a] = min(wlo[a], p[a]), max(whi[a], p[a])
			}
		}
		vp := gfx.PerspectiveReverseZ(cam.FovY, 1280./720, cam.Near).Mul4(mgl32.LookAtV(eye, centre, mgl32.Vec3{0, 1, 0}))
		x0, y0, x1, y1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
		for i := range 8 {
			corner := mgl32.Vec4{wlo[0], wlo[1], wlo[2], 1}
			for a := range 3 {
				if i>>a&1 != 0 {
					corner[a] = whi[a]
				}
			}
			clip := vp.Mul4x1(corner)
			x := (float64(clip[0]/clip[3])*.5 + .5) * 1280
			y := (.5 - float64(clip[1]/clip[3])*.5) * 720
			x0, x1, y0, y1 = math.Min(x0, x), math.Max(x1, x), math.Min(y0, y), math.Max(y1, y)
		}
		want := agent.Rect{X: int(math.Floor(x0)), Y: int(math.Floor(y0))}
		want.W, want.H = int(math.Ceil(x1))-want.X, int(math.Ceil(y1))-want.Y
		near := func(a, b int) bool { return a-b <= 1 && b-a <= 1 }
		if b := box.Box; !near(b.X, want.X) || !near(b.Y, want.Y) || !near(b.W, want.W) || !near(b.H, want.H) || b.W > 120 || b.H > 120 ||
			b.X > 640 || b.X+b.W <= 640 || b.Y > 360 || b.Y+b.H <= 360 {
			t.Fatalf("sample box %+v, the bottle projects to %+v", b, want)
		}
		if dist := eye.Sub(centre).Len(); box.Depth < dist-.01 || box.Depth > dist+.01 {
			t.Fatalf("sample depth %.3f m, want %.3f", box.Depth, dist)
		}
		t.Logf("sample %v: box %+v, depth %.2f m, occlusion %s", bottle, box.Box, box.Depth, box.Occlusion)
	})
}
func TestAgentInstanceQuota(t *testing.T) {
	app, api := startWithAssets(t, "../../../game/rooms", agent.Limits{Entities: agent.Rate{PerSecond: 1, Burst: 760}})
	c := connect(t, api)
	c.ok(agent.MethodSessionOpen, agent.OpenParams{AgentID: "a", Token: token, APIVersion: agent.APIVersion}, nil)
	const w = "edit:store"
	c.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: w}, nil)
	r := rack(0)
	r.Parent = uuid.UUID{}
	c.fail(agent.MethodCmdBatch, agent.BatchParams{World: w, Commands: []agent.BatchCommand{r}}, core.CodeQuota)
	r.Prefab = id(99)
	c.fail(agent.MethodCmdBatch, agent.BatchParams{World: w, Commands: []agent.BatchCommand{r}}, core.CodeInvalid)
	inStore(t, app, w, func(s world.Store) {
		if s.Len() != 0 {
			t.Fatal("partial spawn")
		}
	})
}
