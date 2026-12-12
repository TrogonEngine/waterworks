package main

import (
	"cmp"
	"fmt"
	"image"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/contracts/gfx"
	"github.com/trogonengine/trogon/headless"
	"github.com/trogonengine/trogon/plugins/render"
)

// TestGoldenShadowsMovingCamera is the moving-camera shadow gate (§6
// cascaded shadows; §15 edge case "shadow cascade shimmer"). It draws the
// shadows golden scene for a run of consecutive frames while the camera
// strafes slowly, by a fraction of a shadow texel a frame, and checks
// that the sun's shadows on the ground stay put in the world: each frame,
// reprojected onto the frame before through the ground plane, must match
// it within a tolerance wherever the sun's shadow falls.
//
// Cascades fitted to a sphere (a size the camera's position cannot
// change) and snapped to whole shadow texels rasterize the casters the
// same way every frame, so a shadow edge does not move. Without the snap
// each step slides the shadow maps by a fraction of a texel, the edges
// crawl, and this test fails (checked by turning the snap off in
// sunMatrix: the drifting share of shadow pixels goes from about 1.5% to
// 10% or more, on the software backend and on lavapipe).
//
// The camera moves along its right and up axes only, so each point's
// view depth, and with it the cascade it falls in, stays the same; what
// changes from frame to frame is only where the cascades sit.
//
// The shadow maps are a quarter of the default size: at this small image
// a default texel is a fraction of a pixel and the crawl would hide
// under the filter; 256 texels at 256x144 pixels is the ratio of the
// default maps at 1024x576.
//
// The renderer rotates its shadow filter's taps by a per-pixel noise, so
// a ground point's penumbra changes a little when it crosses into
// another pixel. That noise is uncorrelated from pixel to pixel; a
// shadow edge that moves shifts a run of neighbours the same way. So the
// test averages the signed change over a small window first and only
// then compares with the tolerance.
//
// It always runs on the software backend; GOD3_GOLDEN_BACKENDS adds the
// others, as for the other goldens. GOD3_GOLDEN_OUT keeps the frames of
// a failure.
func TestGoldenShadowsMovingCamera(t *testing.T) {
	skipUnderRace(t)
	for _, b := range goldenBackends() {
		t.Run(string(b), func(t *testing.T) { testShadowsMovingCamera(t, b) })
	}
}

const (
	shimmerFrames     = 6
	shimmerShadowSize = 256
	// The camera's move each frame along its right and up axes, in
	// metres: under a fifth of a texel of the far cascade, which most of
	// the ground in view falls in (35 cm at 256 texels), and about 0.7 of
	// one of the middle cascade (8.6 cm), and of no simple ratio to
	// either, so an unsnapped shadow map lands at a new sub-texel offset
	// every frame.
	shimmerStepRight = 0.061
	shimmerStepUp    = 0.027

	// shimmerDropLuma is how much darker than the unshadowed ground a
	// pixel is to count as in the sun's shadow (or its penumbra).
	shimmerDropLuma = 4
	// shimmerWindow is the side of the window, in pixels, the signed luma
	// change is averaged over.
	shimmerWindow = 5
	// shimmerDriftLuma is the averaged change a pixel may show; past it
	// the shadow around it moved. shimmerMaxDrifting is the share of the
	// shadow pixels allowed past it. Measured on the software backend and
	// lavapipe: at most 1.6% with the snap, 10% to 30% without.
	shimmerDriftLuma   = 4
	shimmerMaxDrifting = 0.04
)

var (
	shimmerEye = mgl32.Vec3{0, 5, 9} // shadowScene's camera
	shimmerAt  = mgl32.Vec3{0, 0.5, -6}
)

// shimmerFrame is one frame's luma and the camera that drew it.
type shimmerFrame struct {
	luma []float64 // row-major
	vp   mgl32.Mat4
	eye  mgl32.Vec3
}

func testShadowsMovingCamera(t *testing.T, b gfx.Backend) {
	w, h := m2Width, m2Height
	var frames []shimmerFrame
	var images []*image.NRGBA
	var unshadowed shimmerFrame // frame 0 without the sun's shadows
	fwd := shimmerAt.Sub(shimmerEye).Normalize()
	right := fwd.Cross(mgl32.Vec3{0, 1, 0}).Normalize()
	up := right.Cross(fwd)
	draw := func(r *render.Renderer, p *gfx.FramePacket, img *image.NRGBA) error {
		read := func() (shimmerFrame, error) {
			if err := r.ReadView(0, img.Pix); err != nil {
				return shimmerFrame{}, err
			}
			v := p.Views[0]
			return shimmerFrame{luma: lumaOf(img), vp: v.Proj.Mul4(v.View), eye: v.View.Inv().Col(3).Vec3()}, nil
		}
		for k := range shimmerFrames {
			off := right.Mul(shimmerStepRight * float32(k)).Add(up.Mul(shimmerStepUp * float32(k)))
			p.Views[0] = headless.Camera(uint32(w), uint32(h), shimmerEye.Add(off), shimmerAt.Add(off), 55)
			p.Frame = uint64(k + 1)
			// One frame per camera position, as a game draws them; the first
			// waits for the renderer to settle.
			var err error
			if k == 0 {
				err = headless.RenderSettled(r, p, img.Pix)
			} else {
				err = r.Render(p)
			}
			if err != nil {
				return err
			}
			f, err := read()
			if err != nil {
				return err
			}
			frames = append(frames, f)
			images = append(images, &image.NRGBA{Pix: append([]byte(nil), img.Pix...), Stride: img.Stride, Rect: img.Rect})
			if k == 0 {
				p.Sun.Shadows = false
				if err := r.Render(p); err != nil {
					return err
				}
				if unshadowed, err = read(); err != nil {
					return err
				}
				p.Sun.Shadows = true
			}
		}
		return nil
	}
	res := renderGolden(t, b, goldenCase{scene: "shadows", width: w, height: h, render: draw, shadowSize: shimmerShadowSize})
	if res == nil {
		return
	}
	for k := 1; k < len(frames); k++ {
		s := compareShimmer(unshadowed, frames[k-1], frames[k], w, h)
		t.Logf("%s frames %d→%d: %s", b, k-1, k, s)
		if s.shadow < 500 {
			t.Fatalf("frames %d→%d: only %d ground pixels in shadow to compare; the scene or camera changed", k-1, k, s.shadow)
		}
		if s.drifting > int(shimmerMaxDrifting*float64(s.shadow)) {
			out := cmp.Or(os.Getenv("GOD3_GOLDEN_OUT"), t.TempDir())
			writePNG(t, filepath.Join(out, fmt.Sprintf("shimmer-%d.%s.png", k-1, b)), images[k-1])
			writePNG(t, filepath.Join(out, fmt.Sprintf("shimmer-%d.%s.png", k, b)), images[k])
			t.Fatalf("frames %d→%d: the sun's shadows moved with the camera (cascade shimmer): %s, allowed %.0f%%; frames in %s",
				k-1, k, s, shimmerMaxDrifting*100, out)
		}
	}
}

// shimmerStats measures how one frame's shadows moved from the frame
// before.
type shimmerStats struct {
	ground   int     // ground pixels seen in both frames
	shadow   int     // of those, in the sun's shadow in either frame
	drifting int     // shadow pixels whose windowed mean change is past shimmerDriftLuma
	maxDrift float64 // the largest windowed mean change
	meanAbs  float64 // the mean absolute change of a shadow pixel, before averaging
}

func (s shimmerStats) String() string {
	return fmt.Sprintf("%d ground pixels, %d in shadow, %d (%.1f%%) drifting by more than %d (largest %.1f), mean change %.2f",
		s.ground, s.shadow, s.drifting, 100*float64(s.drifting)/float64(max(s.shadow, 1)), shimmerDriftLuma, s.maxDrift, s.meanAbs)
}

// compareShimmer finds, for each pixel of frame b that sees the ground
// (y = 0) with nothing in front of it, where the same ground point was
// in frame a, and compares the two lumas there if the point is in the
// sun's shadow in either frame (darker than in u, frame 0 drawn without
// sun shadows).
func compareShimmer(u, a, b shimmerFrame, w, h int) shimmerStats {
	var s shimmerStats
	invB := b.vp.Inv()
	delta := make([]float64, w*h)
	in := make([]bool, w*h)
	var sumAbs float64
	for y := range h {
		for x := range w {
			// A point on the ray through the pixel's centre.
			ndc := mgl32.Vec4{(float32(x)+0.5)/float32(w)*2 - 1, 1 - (float32(y)+0.5)/float32(h)*2, 0.5, 1}
			q := invB.Mul4x1(ndc)
			dir := q.Vec3().Mul(1 / q[3]).Sub(b.eye)
			if dir[1] >= -1e-4 {
				continue // sky
			}
			g := b.eye.Add(dir.Mul(-b.eye[1] / dir[1]))
			if !groundVisible(b.eye, g) || !groundVisible(a.eye, g) || !groundVisible(u.eye, g) {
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
				continue // lit in both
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
			n := 0
			for yy := max(0, y-r); yy <= min(h-1, y+r); yy++ {
				for xx := max(0, x-r); xx <= min(w-1, x+r); xx++ {
					if in[yy*w+xx] {
						sum += delta[yy*w+xx]
						n++
					}
				}
			}
			if n < shimmerWindow*shimmerWindow/2 {
				continue // too few neighbours to tell noise from drift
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

// groundVisible reports whether the ground point g is inside the shadows
// scene's ground and seen from eye with none of the scene's pillars or
// ball in front of it, with a margin so that pixels next to their
// silhouettes do not count.
func groundVisible(eye, g mgl32.Vec3) bool {
	const margin = 0.15
	if g[0] < -29 || g[0] > 29 || g[2] < -49 || g[2] > 9 {
		return false
	}
	for i := range 6 {
		for j := range 3 {
			c := mgl32.Vec3{float32(j-1) * 3, 1.2, -float32(i) * 5}
			e := mgl32.Vec3{0.3 + margin, 1.2 + margin, 0.3 + margin}
			if segmentHitsBox(eye, g, c.Sub(e), c.Add(e)) {
				return false
			}
		}
	}
	c, e := mgl32.Vec3{1.5, 0.6, 1.5}, mgl32.Vec3{0.6 + margin, 0.6 + margin, 0.6 + margin} // the ball's box
	return !segmentHitsBox(eye, g, c.Sub(e), c.Add(e))
}

// segmentHitsBox is the slab test of the segment p→q against an
// axis-aligned box.
func segmentHitsBox(p, q, lo, hi mgl32.Vec3) bool {
	t0, t1 := float32(0), float32(1)
	d := q.Sub(p)
	for k := range 3 {
		if d[k] == 0 {
			if p[k] < lo[k] || p[k] > hi[k] {
				return false
			}
			continue
		}
		a, b := (lo[k]-p[k])/d[k], (hi[k]-p[k])/d[k]
		if a > b {
			a, b = b, a
		}
		if t0, t1 = max(t0, a), min(t1, b); t0 > t1 {
			return false
		}
	}
	return true
}

// project returns where the world point p lands in pixel coordinates
// (pixel centres at .5), and false unless that is at least a pixel and a
// half inside the image, where bilinear has all four neighbours.
func project(vp mgl32.Mat4, p mgl32.Vec3, w, h int) (x, y float64, ok bool) {
	c := vp.Mul4x1(p.Vec4(1))
	if c[3] <= 0 {
		return 0, 0, false
	}
	x = float64((c[0]/c[3]+1)/2) * float64(w)
	y = float64((1-c[1]/c[3])/2) * float64(h)
	return x, y, x >= 1.5 && y >= 1.5 && x <= float64(w)-1.5 && y <= float64(h)-1.5
}

// bilinear samples a luma image at pixel coordinates (centres at .5).
func bilinear(l []float64, w int, x, y float64) float64 {
	x, y = x-0.5, y-0.5
	x0, y0 := int(math.Floor(x)), int(math.Floor(y))
	fx, fy := x-float64(x0), y-float64(y0)
	at := func(x, y int) float64 { return l[y*w+x] }
	top := at(x0, y0)*(1-fx) + at(x0+1, y0)*fx
	bot := at(x0, y0+1)*(1-fx) + at(x0+1, y0+1)*fx
	return top*(1-fy) + bot*fy
}

func lumaOf(img *image.NRGBA) []float64 {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	out := make([]float64, w*h)
	for y := range h {
		for x := range w {
			p := img.Pix[y*img.Stride+x*4:]
			out[y*w+x] = 0.299*float64(p[0]) + 0.587*float64(p[1]) + 0.114*float64(p[2])
		}
	}
	return out
}
