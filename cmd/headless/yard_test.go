//go:build !nullbackend

package main

import (
	"cmp"
	"fmt"
	"image"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/headless"
	"github.com/trogonengine/trogon/render"
	"github.com/trogonengine/waterworks/game/rooms"
	"github.com/trogonengine/waterworks/game/session"
)

// yardApp starts the Waterworks app on a capture route with a fixed
// camera, as the room review does.
type yardApp struct {
	t        *testing.T
	host     *reviewHost
	app      *core.App
	r        *render.Renderer
	renderer *render.Plugin
	w, h     int
}

func newYardApp(t *testing.T, route string, w, h int, shadowSize uint32) *yardApp {
	t.Helper()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	o := headless.Options{Backend: gfx.BackendVulkan, Width: w, Height: h}
	plugins, err := waterworksPlugins(o)
	check(err)
	host := &reviewHost{routeHost: routeHost{file: route, streaming: true}}
	renderer := render.NewPlugin(render.Config{VRAMBudget: 1 << 30, ShadowSize: shadowSize})
	app := core.NewApp(append(plugins, headless.DevicePlugin(o), renderer, host)...)
	if err := app.Start(); err != nil {
		if strings.Contains(err.Error(), gfx.ErrNoAdapter.Error()) && os.Getenv("GOD3_GOLDEN_REQUIRE") != "1" {
			t.Skip(err)
		}
		t.Fatal(err)
	}
	t.Cleanup(func() { check(app.Shutdown()) })
	r := app.MustResource[gfx.Renderer]().(*render.Renderer)
	check(r.SetPreset("Default"))
	check(r.PrewarmBuiltins())
	_, err = host.capture(app, r, uint32(w), uint32(h))
	check(err)
	return &yardApp{t: t, host: host, app: app, r: r, renderer: renderer, w: w, h: h}
}

// frame extracts a packet seen from the fixed camera.
func (y *yardApp) frame(eye, at mgl32.Vec3, fov float32) *gfx.FramePacket {
	y.t.Helper()
	y.host.fixed = headless.Camera(uint32(y.w), uint32(y.h), eye, at, fov)
	pk := y.app.MustResource[*gfx.Packets]()
	pk.Invalidate()
	if err := (core.ManualDriver{}).Step(y.app); err != nil {
		y.t.Fatal(err)
	}
	if err := y.host.presentationErr; err != nil {
		y.t.Fatal(err)
	}
	p, ok := pk.Front()
	if !ok || len(p.Views) != 1 || len(p.Instances) == 0 {
		y.t.Fatal("no yard view")
	}
	return p
}

func (y *yardApp) draw(p *gfx.FramePacket) (*image.NRGBA, uint64) {
	y.t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, y.w, y.h))
	if err := headless.RenderSettled(y.r, p, img.Pix); err != nil {
		y.t.Fatal(err)
	}
	before := y.r.Stats().Draws
	if err := y.r.Render(p); err != nil {
		y.t.Fatal(err)
	}
	if err := y.r.ReadView(0, img.Pix); err != nil {
		y.t.Fatal(err)
	}
	if err := y.renderer.Err(); err != nil {
		y.t.Fatal(err)
	}
	return img, y.r.Stats().Draws - before
}

func requireVulkanGoldens(t *testing.T) {
	for _, b := range goldenBackends(t) {
		if b == gfx.BackendVulkan {
			return
		}
	}
	t.Skip("enable GOD3_GOLDEN_BACKENDS=vulkan for the yard captures")
}

// Room 8 at 1280 x 720, looking north-east across the basin from the
// south-west corner: at most 600 draws, and every rock more than 25 m
// away drawn at its coarsest level of detail.
func TestGoldenYardDrawsAndRockLODs(t *testing.T) {
	requireVulkanGoldens(t)
	y := newYardApp(t, "../../testdata/captures/yard.json", 1280, 720, 0)
	eye, at := mgl32.Vec3{-18, 4.2, 42.5}, mgl32.Vec3{14, -1, 14}
	p := y.frame(eye, at, 60)
	img, draws := y.draw(p)
	rocks := rooms.YardRocks()
	coarsest := uint8(2) // two levels below the full rock
	var far, farCoarse, near, nearFine int
	for i, inst := range p.Instances {
		pos := inst.Transform.Col(3).Vec3()
		for _, rock := range rocks {
			if pos.Sub(rock.Pos).Len() > .01 {
				continue
			}
			level, ok := y.r.InstanceLevel(i)
			if !ok {
				t.Fatal("no level for rock", i)
			}
			d := pos.Sub(eye).Len() - .42*max(rock.Scale[0], rock.Scale[1], rock.Scale[2])*1.15
			switch {
			case d > 25:
				far++
				if level == coarsest {
					farCoarse++
				}
			case d < 10:
				near++
				if level < coarsest {
					nearFine++
				}
			}
		}
	}
	out := t.TempDir()
	if dir := os.Getenv("GOD3_ROOM_REVIEW"); dir != "" {
		out = dir
	}
	writePNG(t, filepath.Join(out, "yard-north-east.png"), img)
	t.Logf("yard north-east: %d draws, %d instances; rocks beyond 25 m %d (coarsest %d), within 10 m %d (finer %d) on %s", draws, len(p.Instances), far, farCoarse, near, nearFine, y.r.Caps().Adapter)
	if draws > 600 || draws == 0 {
		t.Fatalf("%d draws looking north-east across the basin", draws)
	}
	if far < 5 || farCoarse != far {
		t.Fatalf("%d of %d rocks beyond 25 m at the coarsest level", farCoarse, far)
	}
	if near == 0 || nearFine == 0 {
		t.Fatalf("no near rock drawn finer than the coarsest level (%d of %d)", nearFine, near)
	}
}

// The sun's cascades reach 60 m in the yard: ground 30 to 60 m away is
// shadowed, which the hall's 28 m would leave lit. With a 256-texel map
// and a camera that moves a fraction of a texel each frame, the shadows on
// the yard's ground must hold still (cascade shimmer).
func TestGoldenYardCascades(t *testing.T) {
	requireVulkanGoldens(t)
	checkYardShadowReach(t)
	const w, h = 320, 180
	y := newYardApp(t, "../../testdata/captures/yard.json", w, h, shimmerShadowSize)
	// The basin's west wall, the wheel and a lamp post cast the shadows;
	// no rock is in view, so no level of detail switches as it moves.
	eye, at := mgl32.Vec3{2, 5, 24}, mgl32.Vec3{6, 0, 14}
	fwd := at.Sub(eye).Normalize()
	right := fwd.Cross(mgl32.Vec3{0, 1, 0}).Normalize()
	up := right.Cross(fwd)
	blocks := yardBlocks(t)
	var frames []shimmerFrame
	var images []*image.NRGBA
	var unshadowed shimmerFrame
	for k := range shimmerFrames {
		off := right.Mul(shimmerStepRight * float32(k)).Add(up.Mul(shimmerStepUp * float32(k)))
		p := y.frame(eye.Add(off), at.Add(off), 55)
		if p.Sun.ShadowDistance != 60 {
			t.Fatalf("yard shadow distance %v", p.Sun.ShadowDistance)
		}
		img, _ := y.draw(p)
		v := p.Views[0]
		f := shimmerFrame{luma: lumaOf(img), vp: v.Proj.Mul4(v.View), eye: v.View.Inv().Col(3).Vec3()}
		frames = append(frames, f)
		images = append(images, img)
		if k == 0 {
			p.Sun.Shadows = false
			img, _ := y.draw(p)
			unshadowed = shimmerFrame{luma: lumaOf(img), vp: f.vp, eye: f.eye}
			p.Sun.Shadows = true
		}
	}
	for k := 1; k < len(frames); k++ {
		s := compareYardShimmer(unshadowed, frames[k-1], frames[k], w, h, blocks)
		t.Logf("frames %d→%d: %s", k-1, k, s)
		if s.shadow < 300 {
			t.Fatalf("frames %d→%d: only %d ground pixels in shadow", k-1, k, s.shadow)
		}
		if s.drifting > int(shimmerMaxDrifting*float64(s.shadow)) {
			out := cmp.Or(os.Getenv("GOD3_GOLDEN_OUT"), t.TempDir())
			writePNG(t, filepath.Join(out, fmt.Sprintf("yard-%d.png", k-1)), images[k-1])
			writePNG(t, filepath.Join(out, fmt.Sprintf("yard-%d.png", k)), images[k])
			t.Fatalf("frames %d→%d: yard shadows moved with the camera: %s; frames in %s", k-1, k, s, out)
		}
	}
}

// Room 8 stays loaded where it can be seen: from room 2's upper landing
// and from room 1's north door, the yard's ground fills the view south
// through the hall, never the clear colour.
func TestGoldenYardVisibleFromHall(t *testing.T) {
	requireVulkanGoldens(t)
	const w, h = 320, 180
	y := newYardApp(t, "../../testdata/captures/landing.json", w, h, 0)
	if pos := y.host.sim.Position(); !session.YardVisible(pos) || pos[2] > -5 {
		t.Fatal("expected the Keeper on room 2's landing", pos)
	}
	for _, shot := range []struct {
		name    string
		eye, at mgl32.Vec3
	}{
		{"landing", mgl32.Vec3{0, 1.55, -5.9}, mgl32.Vec3{0, .3, 14}},
		{"north-door", mgl32.Vec3{0, 1.55, -3.95}, mgl32.Vec3{0, .1, 14}},
	} {
		p := y.frame(shot.eye, shot.at, 50)
		img, _ := y.draw(p)
		// The yard beyond the hall's open south side, below the horizon.
		ground, sky, hidden := 0, 0, 0
		blocks := yardBlocks(t)
		vp := p.Views[0].Proj.Mul4(p.Views[0].View)
		for z := float32(12); z <= 30; z += 2 {
			for x := float32(-1.5); x <= 1.5; x += .5 {
				g := mgl32.Vec3{x, rooms.YardGround(x, z), z}
				px, py, ok := project(vp, g, w, h)
				if !ok {
					t.Fatalf("%s: yard point %v out of view", shot.name, g)
				}
				if slices.ContainsFunc(blocks, func(b [2]mgl32.Vec3) bool { return segmentHitsBox(shot.eye, g, b[0], b[1]) }) {
					hidden++ // a rock or a post of the yard stands in front
					continue
				}
				c := img.NRGBAAt(int(px), int(py))
				if int(c.G) > int(c.B)+6 {
					ground++
				} else {
					sky++
				}
			}
		}
		out := t.TempDir()
		if dir := os.Getenv("GOD3_ROOM_REVIEW"); dir != "" {
			out = dir
		}
		writePNG(t, filepath.Join(out, "yard-from-"+shot.name+".png"), img)
		t.Logf("%s: %d yard ground samples, %d behind yard objects, %d not ground", shot.name, ground, hidden, sky)
		if sky != 0 || ground < 50 {
			t.Fatalf("%s: %d samples of the yard show no ground", shot.name, sky)
		}
	}
}

// yardBlocks are the yard's boxes, for occlusion.
func yardBlocks(t *testing.T) [][2]mgl32.Vec3 {
	blocks, err := session.LevelBlocks()
	if err != nil {
		t.Fatal(err)
	}
	var out [][2]mgl32.Vec3
	for _, b := range blocks {
		if !b.InYard() {
			continue
		}
		r := b.Size.Mul(.5).Len() // a rotated rock fits in this cube
		e := mgl32.Vec3{r, r, r}
		if b.Rotation == (mgl32.Quat{W: 1}) || b.Rotation.V == (mgl32.Vec3{}) {
			e = b.Size.Mul(.5)
		}
		e = e.Add(mgl32.Vec3{.1, .1, .1})
		out = append(out, [2]mgl32.Vec3{b.Center.Sub(e), b.Center.Add(e)})
	}
	return out
}

// yardGroundHit marches the ray through a pixel to the yard's ground and
// reports the point if nothing of the yard stands in front of it.
func yardGroundHit(f shimmerFrame, x, y, w, h int, blocks [][2]mgl32.Vec3) (mgl32.Vec3, bool) {
	ndc := mgl32.Vec4{(float32(x)+0.5)/float32(w)*2 - 1, 1 - (float32(y)+0.5)/float32(h)*2, 0.5, 1}
	q := f.vp.Inv().Mul4x1(ndc)
	dir := q.Vec3().Mul(1 / q[3]).Sub(f.eye).Normalize()
	if dir[1] >= -1e-3 {
		return mgl32.Vec3{}, false
	}
	return groundAlong(f.eye, dir, blocks)
}

func groundAlong(eye, dir mgl32.Vec3, blocks [][2]mgl32.Vec3) (mgl32.Vec3, bool) {
	var prev mgl32.Vec3
	for s := float32(0); s < 70; s += .05 {
		p := eye.Add(dir.Mul(s))
		if p[0] < rooms.YardMinX || p[0] > rooms.YardMaxX || p[2] < rooms.YardMinZ || p[2] > rooms.YardMaxZ {
			if s > 0 && (p[2] < rooms.YardMinZ || p[0] < rooms.YardMinX || p[0] > rooms.YardMaxX) {
				return mgl32.Vec3{}, false
			}
			prev = p
			continue
		}
		if p[1] <= meshHeight(p[0], p[2]) {
			// Refine the crossing between the last two samples.
			lo, hi := max(s-.05, 0), s
			for range 24 {
				m := (lo + hi) / 2
				q := eye.Add(dir.Mul(m))
				if q[1] <= meshHeight(q[0], q[2]) {
					hi = m
				} else {
					lo = m
				}
			}
			p = eye.Add(dir.Mul(hi))
			// The basin's walls and water are not ground.
			if rooms.InBasin(p[0], p[2]) || rooms.InBasin(prev[0], prev[2]) {
				return mgl32.Vec3{}, false
			}
			for _, b := range blocks {
				if segmentHitsBox(eye, p, b[0], b[1]) {
					return mgl32.Vec3{}, false
				}
			}
			return p, true
		}
		prev = p
	}
	return mgl32.Vec3{}, false
}

// compareYardShimmer is compareShimmer on the yard's height field.
func compareYardShimmer(u, a, b shimmerFrame, w, h int, blocks [][2]mgl32.Vec3) shimmerStats {
	var s shimmerStats
	delta := make([]float64, w*h)
	in := make([]bool, w*h)
	var sumAbs float64
	// Ground pixels whose eight neighbours are ground too: an edge pixel
	// mixes the ground with what stands in front of it.
	ground := make([]mgl32.Vec3, w*h)
	hit := make([]bool, w*h)
	for y := range h {
		for x := range w {
			ground[y*w+x], hit[y*w+x] = yardGroundHit(b, x, y, w, h, blocks)
		}
	}
	for y := 1; y < h-1; y++ {
		for x := 1; x < w-1; x++ {
			g, ok := ground[y*w+x], true
			for dy := -1; dy <= 1; dy++ {
				for dx := -1; dx <= 1; dx++ {
					ok = ok && hit[(y+dy)*w+x+dx]
				}
			}
			if !ok {
				continue
			}
			ax, ay, okA := project(a.vp, g, w, h)
			ux, uy, okU := project(u.vp, g, w, h)
			if !okA || !okU {
				continue
			}
			s.ground++
			i := y*w + x
			la, lu := bilinear(a.luma, w, ax, ay), bilinear(u.luma, w, ux, uy)
			if lu-b.luma[i] < shimmerDropLuma && lu-la < shimmerDropLuma {
				continue
			}
			s.shadow++
			delta[i] = b.luma[i] - la
			in[i] = true
			sumAbs += math.Abs(delta[i])
		}
	}
	if s.shadow > 0 {
		s.meanAbs = sumAbs / float64(s.shadow)
	}
	const r = shimmerWindow / 2
	for y := range h {
		for x := range w {
			if !in[y*w+x] {
				continue
			}
			var sum float64
			var n int
			for dy := -r; dy <= r; dy++ {
				for dx := -r; dx <= r; dx++ {
					xx, yy := x+dx, y+dy
					if xx < 0 || yy < 0 || xx >= w || yy >= h || !in[yy*w+xx] {
						continue
					}
					sum += delta[yy*w+xx]
					n++
				}
			}
			m := math.Abs(sum / float64(n))
			s.maxDrift = max(s.maxDrift, m)
			if m > shimmerDriftLuma {
				s.drifting++
			}
		}
	}
	return s
}

// checkYardShadowReach looks south down the yard from the hall at 1280 x
// 720: ground 31 to 58 m deep in the view is in shadow (the south fence's,
// the lamp posts', the rocks') with the yard's 60 m cascades, and mostly
// lit with 28 m.
func checkYardShadowReach(t *testing.T) {
	t.Helper()
	const w, h = 1280, 720
	y := newYardApp(t, "../../testdata/captures/yard.json", w, h, 0)
	p := y.frame(mgl32.Vec3{-2, 6, 5.5}, mgl32.Vec3{-2, 0, 40}, 60)
	if p.Sun.ShadowDistance != 60 {
		t.Fatalf("yard shadow distance %v", p.Sun.ShadowDistance)
	}
	v := p.Views[0]
	view := shimmerFrame{vp: v.Proj.Mul4(v.View), eye: v.View.Inv().Col(3).Vec3()}
	fwd := v.View.Inv().Col(2).Vec3().Mul(-1)
	lit, _ := y.draw(p)
	p.Sun.Shadows = false
	bare, _ := y.draw(p)
	p.Sun.Shadows, p.Sun.ShadowDistance = true, 28
	near, _ := y.draw(p)
	litL, bareL, nearL := lumaOf(lit), lumaOf(bare), lumaOf(near)
	blocks := yardBlocks(t)
	var far60, far28 int
	for py := range h {
		for px := range w {
			g, ok := yardGroundHit(view, px, py, w, h, blocks)
			// Cascades split the view's depth, not the distance.
			if d := g.Sub(view.eye).Dot(fwd); !ok || d < 31 || d > 58 {
				continue
			}
			i := py*w + px
			if bareL[i]-litL[i] >= shimmerDropLuma {
				far60++
			}
			if bareL[i]-nearL[i] >= shimmerDropLuma {
				far28++
			}
		}
	}
	if dir := os.Getenv("GOD3_ROOM_REVIEW"); dir != "" {
		writePNG(t, filepath.Join(dir, "yard-south-60m.png"), lit)
		writePNG(t, filepath.Join(dir, "yard-south-28m.png"), near)
	}
	t.Logf("ground pixels in shadow 31 to 58 m deep: %d with 60 m cascades, %d with 28 m", far60, far28)
	// The last 28 m cascade's sphere still covers some ground past 28 m
	// deep at the sides of the view, so the 28 m count is not zero.
	if far60 < 500 || far28*2 > far60 {
		t.Fatalf("cascades do not reach the far yard: %d shadowed 31 to 58 m deep, %d at 28 m", far60, far28)
	}
}

// meshHeight is the ground mesh's height at (x, z): the grid of
// rooms.YardGroundMesh, split along the same diagonals, rather than the
// smooth field it samples.
var gridHeights = map[[2]int32]float32{}

func meshHeight(x, z float32) float32 {
	const step = rooms.YardStep
	fx, fz := (x-rooms.YardMinX)/step, (z-rooms.YardMinZ)/step
	i, j := float32(math.Floor(float64(fx))), float32(math.Floor(float64(fz)))
	u, v := fx-i, fz-j
	at := func(di, dj float32) float32 {
		k := [2]int32{int32(i + di), int32(j + dj)}
		if y, ok := gridHeights[k]; ok {
			return y
		}
		y := rooms.YardGround(rooms.YardMinX+(i+di)*step, rooms.YardMinZ+(j+dj)*step)
		gridHeights[k] = y
		return y
	}
	a, b, c, d := at(0, 0), at(1, 0), at(0, 1), at(1, 1)
	if u+v <= 1 {
		return a + (b-a)*u + (c-a)*v
	}
	return d + (c-d)*(1-u) + (b-d)*(1-v)
}
