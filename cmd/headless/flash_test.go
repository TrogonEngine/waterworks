package main

import (
	"errors"
	"fmt"
	"math"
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
	"github.com/trogonengine/waterworks/game/session"
)

// WCAG 2.3.1's general flash threshold: a flash is a pair of opposing
// changes in relative luminance of at least 0.1 where the darker state is
// below 0.8, and an area of about a tenth of the view (341 × 256 of
// 1024 × 768) may not flash more than three times in any second.
const (
	flashDelta   = 0.1
	flashDarker  = 0.8
	flashPerSec  = 3
	flashTiles   = 6 // the view in 6 × 6 tiles; areas are 2 × 2 tiles, 1/9 of it
	flashTickHz  = 60
	flashWidth   = 320
	flashHeight  = 180
	flashMinimum = 500 // frames drawn while a board chases
)

// TestGoldenGalleryFlashes draws every simulation tick of the gallery
// route in which any board's lamp chase is running and audits the whole
// view, and each ninth of it, for flashing: §16.4 room 4 requires the
// chase to change at no more than 3 Hz. The player's own camera walks
// and turns between boards, so its frames count only while it is still;
// four fixed cameras, each facing one board from the gallery's middle,
// count every chase frame.
func TestGoldenGalleryFlashes(t *testing.T) {
	if !slices.Contains(goldenBackends(t), gfx.BackendVulkan) {
		t.Skip("enable GOD3_GOLDEN_BACKENDS=vulkan")
	}
	player := flashRun(t, "gallery", -1)
	still, worst, swing := 0, 0, 0.
	for _, seg := range player.still() {
		still += len(seg.ticks)
		n, _, d := seg.audit()
		worst, swing = max(worst, n), max(swing, d)
	}
	t.Logf("player view: %d chase frames (%d with boards chasing together), %d with the camera still; there at most %d flashes in a second, largest change between frames %.4f",
		len(player.ticks), player.together, still, worst, swing)
	if len(player.ticks) < flashMinimum || still < 100 || worst > flashPerSec {
		t.Fatal("player view fails the audit")
	}
	for board := range 4 {
		r := flashRun(t, "gallery", board)
		n, area, d := r.audit()
		t.Logf("board %d view: %d chase frames, at most %d flashes in a second (area %d), largest change between frames %.4f", board+1, len(r.ticks), n, area, d)
		if len(r.ticks) < flashMinimum || n > flashPerSec {
			t.Fatalf("board %d view fails the audit", board+1)
		}
	}
}

// flashSeries is the luminance of consecutive chase frames: the whole
// view and then each area, with the tick and whether the camera moved
// since the frame before.
type flashSeries struct {
	ticks    []uint64
	lum      [][]float64
	moved    []bool
	together int // frames with more than one board chasing
}

// still splits the series where the camera moved or a frame was skipped.
func (f flashSeries) still() []flashSeries {
	var out []flashSeries
	cur := flashSeries{}
	for i, tick := range f.ticks {
		if i > 0 && (f.moved[i] || tick != f.ticks[i-1]+1) {
			if len(cur.ticks) > 1 {
				out = append(out, cur)
			}
			cur = flashSeries{}
		}
		cur.ticks, cur.lum, cur.moved = append(cur.ticks, tick), append(cur.lum, f.lum[i]), append(cur.moved, false)
	}
	if len(cur.ticks) > 1 {
		out = append(out, cur)
	}
	return out
}

// audit returns the most flashes in a second over all areas, the area,
// and the largest change of any area between consecutive frames.
func (f flashSeries) audit() (worst, worstArea int, swing float64) {
	for a := range f.lum[0] {
		lum := make([]float64, len(f.lum))
		for i, l := range f.lum {
			lum[i] = l[a]
		}
		if n := flashesPerSecond(lum, f.ticks); n > worst {
			worst, worstArea = n, a
		}
		for i := 1; i < len(lum); i++ {
			swing = max(swing, math.Abs(lum[i]-lum[i-1]))
		}
	}
	return worst, worstArea, swing
}

// TestGoldenPlaythroughFlashes draws every tick of the whole game through
// the player's camera. The full view may not flash more than three times
// in any second, walking and turning included, and no ninth of it may
// while the camera is still.
func TestGoldenPlaythroughFlashes(t *testing.T) {
	if testing.Short() {
		t.Skip("draws every tick of the playthrough")
	}
	if !slices.Contains(goldenBackends(t), gfx.BackendVulkan) {
		t.Skip("enable GOD3_GOLDEN_BACKENDS=vulkan")
	}
	all := flashRun(t, "playthrough", -1)
	view := make([]float64, len(all.lum))
	for i, l := range all.lum {
		view[i] = l[0]
	}
	whole := flashesPerSecond(view, all.ticks)
	still, worst := 0, 0
	for _, seg := range all.still() {
		still += len(seg.ticks)
		n, area, _ := seg.audit()
		if n > worst {
			t.Logf("area %d flashes %d times in a second between ticks %d and %d", area, n, seg.ticks[0], seg.ticks[len(seg.ticks)-1])
			worst = n
		}
	}
	t.Logf("%d frames: the whole view at most %d flashes in a second; %d frames with the camera still, an area at most %d", len(all.ticks), whole, still, worst)
	if len(all.ticks) < 5000 || still < 500 {
		t.Fatal("the route drew too few frames")
	}
	if whole > flashPerSec || worst > flashPerSec {
		t.Fatal("the playthrough flashes")
	}
}

// flashRun plays a route through the player's camera (board < 0), or
// facing that gallery board from the middle of the four. It draws every
// tick of the playthrough, and those of the gallery in which a board
// chases.
func flashRun(t *testing.T, route string, board int) flashSeries {
	t.Helper()
	check := func(err error) {
		t.Helper()
		if errors.Is(err, gfx.ErrNoAdapter) {
			t.Skipf("no Vulkan adapter: %v", err)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	o := headless.Options{Backend: gfx.BackendVulkan, Width: flashWidth, Height: flashHeight}
	plugins, err := waterworksPlugins(o)
	check(err)
	host := &routeHost{file: "../../testdata/scenarios/refgame/" + route + ".json", streaming: route == "playthrough"}
	renderer := render.NewPlugin(render.Config{VRAMBudget: 1 << 30})
	app := core.NewApp(append(plugins, headless.DevicePlugin(o), renderer, host)...)
	check(app.Start())
	defer func() { check(app.Shutdown()) }()
	r := app.MustResource[gfx.Renderer]().(*render.Renderer)
	check(r.SetPreset("Default"))
	check(r.PrewarmBuiltins())

	pix := make([]byte, flashWidth*flashHeight*4)
	var out flashSeries
	var drawErr error
	var last mgl32.Mat4
	var fixed *gfx.View
	settled := false
	host.probe = func(tick uint64, h session.Hall) bool {
		boards := 0
		for i, n := range h.Gallery.Columns {
			if n > 0 && n < 8 || h.Gallery.Wait[i] > 0 {
				boards++
			}
		}
		if boards == 0 && route == "gallery" || drawErr != nil {
			return false
		}
		if board >= 0 && fixed == nil {
			var centres [4]mgl32.Vec3
			for _, b := range host.sim.Blocks() {
				if i := b.BoardIndex(); i >= 0 {
					centres[i] = b.Center
				}
			}
			mid := centres[0].Add(centres[1]).Add(centres[2]).Add(centres[3]).Mul(.25)
			v := headless.Camera(flashWidth, flashHeight, mid, centres[board], 70)
			fixed = &v
		}
		// Draw this tick's presentation frame as the game would.
		if drawErr = errors.Join(app.Frame(time.Second/flashTickHz), host.presentationErr); drawErr != nil {
			return false
		}
		pk, ok := app.MustResource[*gfx.Packets]().Front()
		if !ok || len(pk.Views) != 1 {
			drawErr = fmt.Errorf("tick %d: no frame packet", tick)
			return false
		}
		if fixed != nil {
			pk.Views[0] = *fixed
		}
		if !settled {
			// The route drew nothing before the chase: the first frame
			// settles the renderer and its exposure, and is not counted.
			drawErr, settled = headless.RenderSettled(r, pk, pix), true
			return false
		}
		if drawErr = r.Render(pk); drawErr == nil {
			drawErr = r.ReadView(0, pix)
		}
		v := pk.Views[0].View
		out.moved = append(out.moved, len(out.ticks) > 0 && !v.ApproxEqualThreshold(last, 1e-5))
		out.lum = append(out.lum, flashAreas(pix))
		out.ticks = append(out.ticks, tick)
		if boards > 1 {
			out.together++
		}
		last = v
		return false
	}
	_, err = host.capture(app, r, flashWidth, flashHeight)
	check(errors.Join(err, drawErr, renderer.Err()))
	// The game must never wait for a compile once it runs, not even while
	// rooms stream in.
	if n := r.Pipelines().Stats(); n.InFrame != 0 || n.Failed != 0 {
		t.Errorf("%s built pipelines inside a frame: %+v", route, n)
	} else if board < 0 {
		t.Logf("%s: %+v", route, n)
	}
	if len(out.ticks) == 0 {
		t.Fatal("no frames")
	}
	if dir := os.Getenv("GOD3_ROOM_REVIEW"); dir != "" {
		name := route + "-luminance-player.tsv"
		if board >= 0 {
			name = fmt.Sprintf("gallery-luminance-board%d.tsv", board+1)
		}
		f, err := os.Create(filepath.Join(dir, name))
		check(err)
		fmt.Fprintln(f, "tick\tmoved\tview")
		for i, l := range out.lum {
			fmt.Fprintf(f, "%d\t%t\t%.5f\n", out.ticks[i], out.moved[i], l[0])
		}
		check(f.Close())
	}
	return out
}

// flashAreas is the mean relative luminance of the whole view followed by
// that of every 2 × 2 block of tiles, from an sRGB image.
func flashAreas(pix []byte) []float64 {
	var lin [256]float64
	for i := range lin {
		c := float64(i) / 255
		if c <= 0.04045 {
			lin[i] = c / 12.92
		} else {
			lin[i] = math.Pow((c+0.055)/1.055, 2.4)
		}
	}
	var tile [flashTiles][flashTiles]float64
	tw, th := flashWidth/flashTiles, flashHeight/flashTiles
	for y := range flashTiles * th {
		for x := range flashTiles * tw {
			p := pix[(y*flashWidth+x)*4:]
			tile[y/th][x/tw] += 0.2126*lin[p[0]] + 0.7152*lin[p[1]] + 0.0722*lin[p[2]]
		}
	}
	n := float64(tw * th)
	whole := 0.
	for y := range flashTiles {
		for x := range flashTiles {
			tile[y][x] /= n
			whole += tile[y][x]
		}
	}
	out := []float64{whole / flashTiles / flashTiles}
	for y := range flashTiles - 1 {
		for x := range flashTiles - 1 {
			out = append(out, (tile[y][x]+tile[y][x+1]+tile[y+1][x]+tile[y+1][x+1])/4)
		}
	}
	return out
}

// flashesPerSecond counts the transitions of one luminance series that
// move at least flashDelta from the last extreme, the darker side below
// flashDarker, and returns the most flashes (two transitions each) whose
// transitions all fall within one second of ticks.
func flashesPerSecond(lum []float64, ticks []uint64) int {
	var at []uint64
	ext, dir := lum[0], 0 // the last extreme and the direction since it
	for i, v := range lum {
		switch {
		case dir == 1 && v > ext, dir == -1 && v < ext:
			ext = v // the swing continues
		case min(v, ext) >= flashDarker:
		case dir != 1 && v-ext >= flashDelta:
			at, ext, dir = append(at, ticks[i]), v, 1
		case dir != -1 && ext-v >= flashDelta:
			at, ext, dir = append(at, ticks[i]), v, -1
		}
	}
	most := 0
	for i := range at {
		j := i
		for j < len(at) && at[j]-at[i] < flashTickHz {
			j++
		}
		most = max(most, (j-i)/2)
	}
	return most
}

// The counter must see a fast flicker and ignore a slow or small one.
func TestFlashesPerSecond(t *testing.T) {
	ticks := make([]uint64, 240)
	for i := range ticks {
		ticks[i] = uint64(i)
	}
	wave := func(period int, low, high float64) []float64 {
		out := make([]float64, len(ticks))
		for i := range out {
			out[i] = low
			if i/(period/2)%2 == 1 {
				out[i] = high
			}
		}
		return out
	}
	for _, c := range []struct {
		name        string
		lum         []float64
		least, most int
	}{
		{"10 Hz", wave(6, .1, .5), 9, 10},
		{"2 Hz", wave(30, .1, .5), 1, 3},
		{"small 10 Hz", wave(6, .1, .15), 0, 0},
		{"bright 10 Hz", wave(6, .85, .99), 0, 0},
	} {
		if n := flashesPerSecond(c.lum, ticks); n < c.least || n > c.most {
			t.Errorf("%s: %d flashes in a second", c.name, n)
		}
	}
}
