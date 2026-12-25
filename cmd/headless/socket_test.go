package main

import (
	"encoding/json"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/headless"
	"github.com/trogonengine/trogon/render"
	"github.com/trogonengine/waterworks/game/autopilot"
	"github.com/trogonengine/waterworks/game/characters"
)

// Stop during a carry run. Draw two consecutive 144 Hz frames between
// simulation ticks. Recover the hand from the actual uploaded joint data,
// independently of the socket used to place the fuse. A second render with
// the fuse removed checks that both images really show it at that location.
func TestGoldenCarriedFuse144Hz(t *testing.T) {
	if !slices.Contains(goldenBackends(t), gfx.BackendVulkan) {
		t.Skip("enable Vulkan for the socket pair")
	}
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	f, err := os.Open("../../testdata/scenarios/refgame/fuse.json")
	check(err)
	sc, err := autopilot.Parse(f)
	check(f.Close())
	check(err)
	sc.Capture, sc.Mutation = true, nil
	sc.Steps = sc.Steps[:28]
	b, err := json.Marshal(sc)
	check(err)
	const w, h = 960, 540
	routeFile := filepath.Join(t.TempDir(), "carry.json")
	o := headless.Options{Backend: gfx.BackendVulkan, Width: w, Height: h, Debug: os.Getenv("GOD3_GOLDEN_DEBUG") == "1"}
	check(os.WriteFile(routeFile, b, 0600))
	plugins, err := waterworksPlugins(o)
	check(err)
	host := &routeHost{file: routeFile}
	app := core.NewApp(append(plugins, headless.DevicePlugin(o), render.NewPlugin(render.Config{}), host)...)
	check(app.Start())
	defer func() { check(app.Shutdown()) }()
	r := app.MustResource[gfx.Renderer]().(*render.Renderer)
	check(r.PrewarmBuiltins())
	_, err = host.capture(app, r, w, h)
	check(err)
	if !host.sim.Hall().Carrying {
		t.Fatal("route must stop in carry")
	}
	actor, err := characters.Load(r, "keeper")
	check(err)
	defer actor.Close(r)
	joint := slices.IndexFunc(actor.Binding.Joints, func(node uint32) bool { return actor.Nodes[node].Name == "hand_r" })
	if joint < 0 {
		t.Fatal("missing hand")
	}
	bind := mgl32.Mat4(actor.Binding.InverseBind[joint]).Inv()
	var previous float32
	for i := range 2 {
		check(app.Frame(time.Duration(i+1)*time.Second/144 - time.Duration(i)*time.Second/144))
		check(host.presentationErr)
		p, _ := app.MustResource[*gfx.Packets]().Front()
		if p.Alpha <= previous || len(p.Palettes) == 0 || p.Palettes[0].Count != 45 {
			t.Fatal("missing interpolated Keeper", i, p.Alpha, previous)
		}
		previous = p.Alpha
		fuse := slices.IndexFunc(p.Instances, func(inst gfx.Instance) bool { return inst.Color == (mgl32.Vec4{1, .56, .03, 1}) })
		keeper := slices.IndexFunc(p.Instances, func(inst gfx.Instance) bool { return inst.Palette == 1 })
		if fuse < 0 || keeper < 0 {
			t.Fatal("missing draw", fuse, keeper)
		}
		vp := p.Views[0].Proj.Mul4(p.Views[0].View)
		project := func(m mgl32.Mat4) mgl32.Vec2 {
			v := vp.Mul4x1(m.Col(3))
			return mgl32.Vec2{(1 + v[0]/v[3]) * w / 2, (1 - v[1]/v[3]) * h / 2}
		}
		hand := project(p.Instances[keeper].Transform.Mul4(p.Joints[int(p.Palettes[0].First)+joint]).Mul4(bind))
		center := project(p.Instances[fuse].Transform)
		delta := hand.Sub(center).Len()
		if !(delta <= 1) {
			t.Fatal("pixel error", delta)
		}
		img := image.NewNRGBA(image.Rect(0, 0, w, h))
		check(r.ReadView(0, img.Pix))
		if dir := os.Getenv("GOD3_GOLDEN_OUT"); dir != "" {
			writePNG(t, filepath.Join(dir, fmt.Sprintf("carry-%d.png", i)), img)
		}
		without := *p
		without.Instances = slices.Delete(slices.Clone(p.Instances), fuse, fuse+1)
		ref := image.NewNRGBA(img.Bounds())
		check(headless.RenderSettled(r, &without, ref.Pix))
		if dir := os.Getenv("GOD3_GOLDEN_OUT"); dir != "" {
			writePNG(t, filepath.Join(dir, fmt.Sprintf("empty-hand-%d.png", i)), ref)
		}
		n := 0
		for y := int(hand[1]) - 16; y <= int(hand[1])+16; y++ {
			for x := int(hand[0]) - 16; x <= int(hand[0])+16; x++ {
				// A shaded orange fuse can be darker than the illuminated
				// floor behind it. Require a visible change AND the fuse hue.
				c := img.NRGBAAt(x, y)
				delta := int(c.R) - int(ref.NRGBAAt(x, y).R)
				if (delta > 20 || delta < -20) && int(c.R)-int(c.G) > 20 && c.G > c.B {
					n++
				}
			}
		}
		t.Logf("alpha %.5f hand %v fuse %v delta %.6f px, %d fuse pixels", p.Alpha, hand, center, delta, n)
		if n < 20 {
			t.Fatal("no fuse at the projected hand")
		}
	}
}
