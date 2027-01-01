//go:build !nullbackend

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

	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/waterworks/game/session"
)

// The renderer poses the characters in view and no others, whichever way
// the camera looks in the depot: down the aisle, at one bay, and at a wall
// with all the depot's tenders behind it. Walls do not hide a character
// from the count: the pump hall's tender, past the south wall, has a pose.
func TestGoldenDepotPosesFacingWall(t *testing.T) {
	requireVulkanGoldens(t)
	y := newYardApp(t, "../../testdata/captures/depot.json", 320, 180, 0)
	sim := y.host.sim
	for _, shot := range []struct {
		name     string
		eye, at  mgl32.Vec3
		min, max int
	}{
		{"aisle", mgl32.Vec3{10, -1.2, -47.6}, mgl32.Vec3{10, -3.6, -60}, 30, 62},
		{"south wall", mgl32.Vec3{10, -2.9, -47.6}, mgl32.Vec3{10, -2.9, -40}, 0, 1},
		{"north wall", mgl32.Vec3{4, -2.9, -66}, mgl32.Vec3{4, -2.9, -70}, 0, 0},
		{"bays", mgl32.Vec3{5, -2.9, -52.7}, mgl32.Vec3{1.6, -3.8, -56}, 1, 40},
	} {
		p := y.frame(shot.eye, shot.at, 60)
		y.draw(p)
		// A character is a capsule: 0.6 m around the chest covers it.
		seen := func(c mgl32.Vec3, r float32) bool {
			local := p.Views[0].View.Mul4x1(c.Vec4(1)).Vec3()
			half := float64(mgl32.DegToRad(60)) / 2
			sin, cos := math.Sincos(half)
			sinX, cosX := math.Sincos(math.Atan(math.Tan(half) * 320 / 180))
			depth := float64(-local[2])
			up, side := math.Abs(float64(local[1])), math.Abs(float64(local[0]))
			return depth > -float64(r) && up*cos-depth*sin < float64(r) && side*cosX-depth*sinX < float64(r)
		}
		want := 0
		for i := range session.DepotTenders {
			if seen(sim.DepotTenderPosition(i).Add(mgl32.Vec3{0, .6, 0}), 1) {
				want++
			}
		}
		if seen(sim.TenderPosition().Add(mgl32.Vec3{0, .6, 0}), 1) {
			want++
		}
		if seen(sim.Position().Add(mgl32.Vec3{0, .9, 0}), 1.15) {
			want++
		}
		got := y.r.Stats().PoseSamples
		t.Logf("%s: %d poses, %d characters in view", shot.name, got, want)
		if got != want || got < shot.min || got > shot.max {
			t.Errorf("%s: %d poses for %d characters in view, expected %d to %d", shot.name, got, want, shot.min, shot.max)
		}
	}
}

// The finale's spray over the water under a moving camera. Spray and water
// are both transparent: if their order flipped from one frame to the next,
// the spray would vanish behind the water and come back. So its share of
// the picture, the difference between the frame with and without it, must
// change smoothly, and nothing may change where there is no spray.
func TestGoldenFinaleSprayMovingCamera(t *testing.T) {
	requireVulkanGoldens(t)
	if testing.Short() {
		t.Skip("32 settled frames take a minute on lavapipe")
	}
	const (
		w, h   = 320, 180
		frames = 8
	)
	y := newYardApp(t, "../../testdata/captures/finale.json", w, h, 0)
	if yard := y.host.sim.Hall().Yard; !yard.Turned() || yard.Full() {
		t.Fatal("the capture route does not end while the water rises")
	}
	eye, at := mgl32.Vec3{13, 2.2, 26}, mgl32.Vec3{8.6, -.8, 22} // over the basin
	right := at.Sub(eye).Cross(mgl32.Vec3{0, 1, 0}).Normalize()
	out := cmp.Or(os.Getenv("GOD3_GOLDEN_OUT"), t.TempDir())
	for _, moving := range []bool{false, true} {
		name := "still water"
		if moving {
			name = "rising water"
		}
		var last float64
		var previous *image.NRGBA
		for k := range frames {
			if moving {
				if err := y.host.sim.Step(session.Frame{Tick: y.host.sim.Tick() + 1}); err != nil {
					t.Fatal(err)
				}
			}
			off := right.Mul(.04 * float32(k)).Add(mgl32.Vec3{0, .02 * float32(k), 0})
			p := y.frame(eye.Add(off), at.Add(off), 50)
			with, _ := y.draw(p)
			all := p.Billboards
			var rest []gfx.Billboard
			spray := make([]bool, w*h)
			vp := p.Views[0].Proj.Mul4(p.Views[0].View)
			count := 0
			for _, b := range all {
				if b.Emitter != 30 && b.Emitter != 31 {
					rest = append(rest, b)
					continue
				}
				count++
				markSpray(spray, vp, b, w, h)
			}
			p.Billboards = rest
			without, _ := y.draw(p)
			p.Billboards = all
			if count < 300 {
				t.Fatalf("%s, frame %d: %d spray particles", name, k, count)
			}
			a, b := lumaOf(with), lumaOf(without)
			var share float64
			stray := 0
			for i := range a {
				d := math.Abs(a[i] - b[i])
				share += d
				if d > 8 && !spray[i] {
					stray++
				}
			}
			fail := ""
			switch {
			case share < 20000:
				fail = "the spray does not show"
			case stray > 0:
				fail = fmt.Sprintf("%d pixels changed away from the spray", stray)
			case k > 0 && math.Abs(share-last) > .1*last:
				fail = fmt.Sprintf("the spray's share went from %.0f to %.0f", last, share)
			}
			if k == 0 || k == frames-1 || fail != "" {
				t.Logf("%s, frame %d: %d particles, share %.0f", name, k, count, share)
				writePNG(t, filepath.Join(out, fmt.Sprintf("spray-%v-%d.png", moving, k)), with)
			}
			if fail != "" {
				if previous != nil {
					writePNG(t, filepath.Join(out, fmt.Sprintf("spray-%v-%d.png", moving, k-1)), previous)
				}
				t.Fatalf("%s, frame %d: %s; frames in %s", name, k, fail, out)
			}
			last, previous = share, with
		}
	}
}

// markSpray marks the pixels a particle can touch, with a margin for bloom
// and edge filtering.
func markSpray(mask []bool, vp mgl32.Mat4, b gfx.Billboard, w, h int) {
	c := vp.Mul4x1(b.Position.Vec4(1))
	if c[3] <= 0 {
		return
	}
	x := (float64(c[0]/c[3]) + 1) / 2 * float64(w)
	y := (1 - float64(c[1]/c[3])) / 2 * float64(h)
	r := float64(b.HalfSize.Len()/c[3])*float64(h)*1.1 + 12
	for py := max(0, int(y-r)); py <= min(h-1, int(y+r)); py++ {
		for px := max(0, int(x-r)); px <= min(w-1, int(x+r)); px++ {
			mask[py*w+px] = true
		}
	}
}
