package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"image"
	"image/png"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/headless"
	"github.com/trogonengine/trogon/render"
)

// The golden-image test (§6): render the test scene on each backend and
// compare it with a committed reference, with a tolerance, never byte for
// byte across backends.
//
// It runs on the software backend, which needs no driver, unless
// GOD3_TEST_SOFTWARE=0 (then only TestGolden does). Other
// backends run when listed in GOD3_GOLDEN_BACKENDS (comma-separated, for
// example "vulkan"); a backend with no adapter here is skipped, unless
// GOD3_GOLDEN_REQUIRE=1, which CI sets so a missing driver fails the job.
// GOD3_GOLDEN_DEBUG=1 turns on backend validation; any error the backend
// logs then fails the test.
//
// Regenerate the reference with: go test ./cmd/headless -run Golden -update
// -reason "..." -reviewer "..." (see golden_review_test.go).
var update = flag.Bool("update", false, "rewrite the golden image from the software backend")

const (
	goldenName   = "headless-cubes"
	goldenDir    = "../../testdata/golden"
	goldenWidth  = 480
	goldenHeight = 270

	// Tolerances. S0 measured, against the software backend: DX12 (WARP)
	// 0 pixels differ, Vulkan (llvmpipe) 11 pixels by 1, Metal (x86) 30
	// pixels by 1, Metal (arm) 2 pixels with one at 155 (a triangle edge).
	pixelThreshold = 8     // a pixel "differs" if a channel moves by more
	maxDiffering   = 0.001 // fraction of pixels allowed to differ
	minSSIM        = 0.99  // mean structural similarity on luma
)

// goldenBackends lists the backends to draw on, and skips t when there is
// none. GOD3_TEST_SOFTWARE=0 leaves the software backend out, as CI does:
// its interpreter takes minutes, and the pictures that count are the
// graphics card's. -update always draws in software, which makes the
// references.
func goldenBackends(t testing.TB) []gfx.Backend {
	t.Helper()
	var out []gfx.Backend
	if *update || os.Getenv("GOD3_TEST_SOFTWARE") != "0" {
		out = append(out, gfx.BackendSoftware)
	}
	for _, b := range strings.Split(os.Getenv("GOD3_GOLDEN_BACKENDS"), ",") {
		if b = strings.TrimSpace(b); b != "" && b != string(gfx.BackendSoftware) {
			out = append(out, gfx.Backend(b))
		}
	}
	if len(out) == 0 {
		t.Skip("GOD3_TEST_SOFTWARE=0 and GOD3_GOLDEN_BACKENDS names no other backend")
	}
	return out
}

// goldenCase is one golden image: a scene at a size.
type goldenCase struct {
	frames        int
	route         string
	probe         routeProbe
	name          string // file name in testdata/golden, without .png
	scene         string
	width, height int
	render        func(r *render.Renderer, p *gfx.FramePacket, img *image.NRGBA) error
	bucket        uint32 // render.Config.TargetBucket; 0 is the default
	shadowSize    uint32 // render.Config.ShadowSize; 0 is the default
}

// The M2 scenes are smaller than the M1 one: the software backend runs
// every pass in an interpreter.
const m2Width, m2Height = 256, 144

// TestGolden draws in software even with GOD3_TEST_SOFTWARE=0: the game
// falls back to that backend on a computer without a usable card.
func TestGolden(t *testing.T) {
	backends := []gfx.Backend{gfx.BackendSoftware}
	if os.Getenv("GOD3_GOLDEN_BACKENDS") != "" {
		backends = goldenBackends(t)
		if !slices.Contains(backends, gfx.BackendSoftware) {
			backends = append(backends, gfx.BackendSoftware)
		}
	}
	for _, b := range backends {
		t.Run(string(b), func(t *testing.T) {
			testGolden(t, b, goldenCase{name: goldenName, scene: "cubes", width: goldenWidth, height: goldenHeight})
		})
	}
}

// TestGoldenWorld is the M2 wiring end to end: the test scene as entities
// in a world store, its meshes served as assets, extracted by the scene
// renderer. It must match the hand-built scene's golden image.
func TestGoldenWorld(t *testing.T) {
	skipUnderRace(t)
	for _, b := range goldenBackends(t) {
		t.Run(string(b), func(t *testing.T) {
			testGolden(t, b, goldenCase{name: goldenName, scene: "world", width: goldenWidth, height: goldenHeight})
		})
	}
}

// TestGoldenM2 covers the M2 renderer: metallic-roughness PBR, image-based
// lighting from the sky, cascaded sun shadows, shadowed spot lights, room
// probes with box projection against the sky's light leak, ambient
// occlusion, BC-compressed textures and normal maps, and tone mapping.
func TestGoldenM2(t *testing.T) {
	skipUnderRace(t)
	cases := []goldenCase{
		{name: "m2-pbr", scene: "pbr"},
		{name: "m2-shadows", scene: "shadows"},
		{name: "m2-room-probe", scene: "room"},
		{name: "m2-room-noprobe", scene: "room-noprobe"},
		{name: "m2-textures", scene: "textures"},
		{name: "m3-lighting", scene: "lighting"},
		{name: "m3-raytrace", scene: "lighting-rt"},
		{name: "m3-gi", scene: "gi"},
		{name: "m3-clusters", scene: "clusters"},
	}
	for _, b := range goldenBackends(t) {
		for _, c := range cases {
			c.width, c.height = m2Width, m2Height
			t.Run(string(b)+"/"+c.scene, func(t *testing.T) { testGolden(t, b, c) })
		}
	}
}

// TestGoldenBCDecode renders the texture scene with the GPU decoding the
// BC textures and with package bc's decoder (the fallback for devices
// without BC): the two must agree within the golden tolerance.
func TestGoldenBCDecode(t *testing.T) {
	skipUnderRace(t)
	for _, b := range goldenBackends(t) {
		t.Run(string(b), func(t *testing.T) {
			gpu := renderGolden(t, b, goldenCase{scene: "textures", width: m2Width, height: m2Height})
			cpu := renderGolden(t, b, goldenCase{scene: "textures-rgba8", width: m2Width, height: m2Height})
			if gpu == nil || cpu == nil {
				return
			}
			d := compareImages(gpu.Image, cpu.Image)
			t.Logf("GPU vs CPU decode: %s", d)
			if allowed := int(maxDiffering * float64(len(gpu.Image.Pix)/4)); d.differing > allowed || d.ssim < minSSIM {
				t.Fatalf("the CPU BC decoder disagrees with the GPU: %s", d)
			}
		})
	}
}

// TestGoldenErrorMaterial: a material whose shader does not compile draws
// with the magenta error material (§3 error policy; the M2 exit gate),
// fixing the shader by hot reload draws it properly, and a bad reload
// keeps the last good pipeline: the frame after it is the same image.
func TestGoldenErrorMaterial(t *testing.T) {
	var fixed, afterBad []byte
	reload := func(r *render.Renderer, p *gfx.FramePacket, img *image.NRGBA) error {
		if err := headless.RenderSettled(r, p, img.Pix); err != nil {
			return err
		}
		if !hasMagenta(img) {
			return errors.New("the broken material is not drawn with the error material")
		}
		if s := r.Stats().Shaders; s.ErrorDraws == 0 {
			return fmt.Errorf("no error draws counted: %+v", s)
		}
		if err := r.ReloadShader("test.broken", headless.FlatShader()); err != nil {
			return err
		}
		if err := headless.RenderSettled(r, p, img.Pix); err != nil {
			return err
		}
		fixed = slices.Clone(img.Pix)
		if hasMagenta(img) {
			return errors.New("the fixed material still draws with the error material")
		}
		if err := r.ReloadShader("test.broken", headless.BrokenShader); err == nil || !strings.Contains(err.Error(), "test.broken:7") {
			return fmt.Errorf("a bad reload was accepted or did not name its line: %v", err)
		}
		if err := headless.RenderSettled(r, p, img.Pix); err != nil {
			return err
		}
		afterBad = slices.Clone(img.Pix)
		// Leave the error image for the golden comparison.
		return nil
	}
	for _, b := range goldenBackends(t) {
		t.Run(string(b), func(t *testing.T) {
			res := renderGolden(t, b, goldenCase{name: "m2-error-fixed", scene: "error", width: m2Width, height: m2Height, render: reload})
			if res == nil {
				return
			}
			if !bytes.Equal(fixed, afterBad) {
				t.Fatal("the frame after a bad reload differs: the last good pipeline was not kept")
			}
			if s := res.Stats.Shaders; s.Reloads != 1 || s.ReloadFailures != 1 {
				t.Fatalf("shader stats %+v", s)
			}
			checkGolden(t, b, "m2-error-fixed", res.Image)
			// The error material itself, from a fresh renderer.
			testGolden(t, b, goldenCase{name: "m2-error", scene: "error", width: m2Width, height: m2Height})
		})
	}
}

// skipUnderRace skips a golden test that only adds scenes: under the race
// detector the software rasterizer would take most of ci.yml's ten-minute
// test limit on them. render.yml runs them without it, and the renderer's
// goroutines are raced by plugins/render's tests, TestGolden and
// TestGoldenErrorMaterial (a hot reload while frames render).
func skipUnderRace(t *testing.T) {
	t.Helper()
	if raceDetector {
		t.Skip("scene goldens are slow under -race; render.yml runs them")
	}
}

// hasMagenta reports whether at least 1% of the image is the error
// material's magenta.
func hasMagenta(img *image.NRGBA) bool {
	n := 0
	for i := 0; i < len(img.Pix); i += 4 {
		if p := img.Pix[i:]; p[0] > 200 && p[1] < 80 && p[2] > 200 {
			n++
		}
	}
	return n*100 > len(img.Pix)/4
}

func testGolden(t *testing.T, backend gfx.Backend, c goldenCase) {
	t.Helper()
	res := renderGolden(t, backend, c)
	if res == nil {
		return
	}
	checkGolden(t, backend, c.name, res.Image)
}

// renderGolden renders a case and checks what every golden render must
// hold: no leaked GPU handles, no validation errors with
// GOD3_GOLDEN_DEBUG=1, no pipeline compiled inside a frame. It returns nil
// when the backend has no adapter and the test was skipped.
func renderGolden(t *testing.T, backend gfx.Backend, c goldenCase) *headless.Result {
	requirePixels(t)
	t.Helper()
	logs := &countingHandler{}
	debug := os.Getenv("GOD3_GOLDEN_DEBUG") == "1"
	// The library reports a GPU object collected without Release through
	// slog's default logger; count those as leaks.
	prev := slog.Default()
	slog.SetDefault(slog.New(logs))
	defer slog.SetDefault(prev)

	o := headless.Options{Backend: backend, Width: c.width, Height: c.height,
		Debug: debug, Logger: slog.New(logs), Scene: c.scene, Frames: c.frames, Render: c.render, TargetBucket: c.bucket, ShadowSize: c.shadowSize}
	o.Build = projectScenes()[c.scene]
	if err := configureRoute(&o, routeHost{file: c.route, probe: c.probe}); err != nil {
		t.Fatal(err)
	}
	res, err := headless.RenderScene(o)
	if errors.Is(err, gfx.ErrNoAdapter) {
		if os.Getenv("GOD3_GOLDEN_REQUIRE") == "1" {
			t.Fatalf("GOD3_GOLDEN_REQUIRE=1 and %s has no adapter: %v", backend, err)
		}
		t.Skipf("no %s adapter on this machine: %v", backend, err)
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%s\n%s", backend, res.Describe())

	// Zero leaked GPU handles: every object was released before the device
	// closed (the device reports any it had to free itself), and none was
	// left for the garbage collector.
	if res.Shutdown != nil {
		t.Errorf("shutdown: %v", res.Shutdown)
	}
	for range 3 {
		runtime.GC()
	}
	if n := logs.count("released by GC"); n != 0 {
		t.Errorf("%d GPU objects were collected without Release", n)
	}
	if debug {
		if n := logs.errors(); n != 0 {
			t.Errorf("the backend logged %d errors with validation on: %s", n, logs.first())
		}
	}
	if res.Stats.Pipelines.InFrame != 0 {
		t.Errorf("%d pipelines compiled inside the frame; prewarm missed them", res.Stats.Pipelines.InFrame)
	}
	return res
}

// checkGolden compares img with the committed golden image name, or with
// -update on the software backend rewrites it.
func checkGolden(t *testing.T, backend gfx.Backend, name string, img *image.NRGBA) {
	t.Helper()
	if *update && backend == gfx.BackendSoftware {
		changed, err := replaceGolden(goldenDir, name+".png", img, *updateReason, *updateReviewer)
		if err != nil {
			t.Fatal(err)
		}
		if changed {
			t.Logf("updated %s", name)
		}
	}

	ref := readGolden(t, backend, name)
	d := compareImages(ref, img)
	t.Logf("%s %s vs golden: %s", backend, name, d)
	allowed := int(maxDiffering * float64(len(img.Pix)/4))
	if d.differing > allowed || d.ssim < minSSIM {
		out := os.Getenv("GOD3_GOLDEN_OUT")
		if out == "" {
			out = t.TempDir()
		}
		writePNG(t, filepath.Join(out, name+"."+string(backend)+".png"), img)
		t.Fatalf("%s differs from the golden image %s: %d pixels over %d (allowed %d), SSIM %.5f (min %.3f); output in %s",
			backend, name, d.differing, pixelThreshold, allowed, d.ssim, minSSIM, out)
	}
}

// readGolden reads the per-backend reference if one is committed, else the
// shared one.
func readGolden(t *testing.T, backend gfx.Backend, goldenName string) *image.NRGBA {
	t.Helper()
	for _, name := range []string{goldenName + "." + string(backend) + ".png", goldenName + ".png"} {
		f, err := os.Open(filepath.Join(goldenDir, name))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		img, err := png.Decode(f)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		n, ok := img.(*image.NRGBA)
		if !ok {
			n = image.NewNRGBA(img.Bounds())
			for y := img.Bounds().Min.Y; y < img.Bounds().Max.Y; y++ {
				for x := img.Bounds().Min.X; x < img.Bounds().Max.X; x++ {
					n.Set(x, y, img.At(x, y))
				}
			}
		}
		return n
	}
	t.Fatalf("no golden image %s in %s; run with -update", goldenName, goldenDir)
	return nil
}

func writePNG(t *testing.T, path string, img *image.NRGBA) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

type imageDiff struct {
	differing int     // pixels with a channel off by more than pixelThreshold
	changed   int     // pixels that differ at all
	maxDelta  int     // largest channel difference
	ssim      float64 // mean SSIM over 8x8 luma windows
	firstAt   []image.Point
}

func (d imageDiff) String() string {
	return fmt.Sprintf("%d pixels differ, %d by more than %d, largest channel difference %d, SSIM %.5f, first at %v",
		d.changed, d.differing, pixelThreshold, d.maxDelta, d.ssim, d.firstAt)
}

// compareImages measures the largest channel difference and the mean
// structural similarity (SSIM) of two images of the same size.
func compareImages(a, b *image.NRGBA) imageDiff {
	var d imageDiff
	if a.Bounds() != b.Bounds() {
		d.differing, d.ssim = math.MaxInt, 0
		return d
	}
	w, h := a.Bounds().Dx(), a.Bounds().Dy()
	for i := 0; i < len(a.Pix); i += 4 {
		m := 0
		for c := range 4 {
			m = max(m, absInt(int(a.Pix[i+c])-int(b.Pix[i+c])))
		}
		if m > 0 {
			d.changed++
			if len(d.firstAt) < 5 {
				d.firstAt = append(d.firstAt, image.Pt((i/4)%w, (i/4)/w))
			}
		}
		if m > pixelThreshold {
			d.differing++
		}
		d.maxDelta = max(d.maxDelta, m)
	}
	luma := func(img *image.NRGBA, x, y int) float64 {
		p := img.Pix[y*img.Stride+x*4:]
		return 0.299*float64(p[0]) + 0.587*float64(p[1]) + 0.114*float64(p[2])
	}
	const win = 8
	const c1, c2 = (0.01 * 255) * (0.01 * 255), (0.03 * 255) * (0.03 * 255)
	var sum float64
	n := 0
	for y0 := 0; y0+win <= h; y0 += win {
		for x0 := 0; x0+win <= w; x0 += win {
			var ma, mb, va, vb, cov float64
			for y := y0; y < y0+win; y++ {
				for x := x0; x < x0+win; x++ {
					ma += luma(a, x, y)
					mb += luma(b, x, y)
				}
			}
			ma /= win * win
			mb /= win * win
			for y := y0; y < y0+win; y++ {
				for x := x0; x < x0+win; x++ {
					da, db := luma(a, x, y)-ma, luma(b, x, y)-mb
					va += da * da
					vb += db * db
					cov += da * db
				}
			}
			va /= win*win - 1
			vb /= win*win - 1
			cov /= win*win - 1
			sum += ((2*ma*mb + c1) * (2*cov + c2)) / ((ma*ma + mb*mb + c1) * (va + vb + c2))
			n++
		}
	}
	d.ssim = sum / float64(n)
	return d
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// countingHandler records log messages at warning level and above, and
// counts the errors other than the renderer's own ("render: ..."), which
// tests that break a shader on purpose expect.
type countingHandler struct {
	mu       sync.Mutex
	msgs     []string
	errCount int
}

func (h *countingHandler) Enabled(_ context.Context, l slog.Level) bool { return l >= slog.LevelWarn }
func (h *countingHandler) WithAttrs([]slog.Attr) slog.Handler           { return h }
func (h *countingHandler) WithGroup(string) slog.Handler                { return h }
func (h *countingHandler) Handle(_ context.Context, r slog.Record) error {
	msg := r.Level.String() + ": " + r.Message
	r.Attrs(func(a slog.Attr) bool { msg += " " + a.String(); return true })
	h.mu.Lock()
	defer h.mu.Unlock()
	h.msgs = append(h.msgs, msg)
	if r.Level >= slog.LevelError && !strings.HasPrefix(r.Message, "render: ") {
		h.errCount++
	}
	return nil
}

func (h *countingHandler) count(substr string) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	n := 0
	for _, m := range h.msgs {
		if strings.Contains(m, substr) {
			n++
		}
	}
	return n
}

func (h *countingHandler) errors() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.errCount
}

func (h *countingHandler) first() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return strings.Join(h.msgs[:min(len(h.msgs), 4)], " | ")
}

func TestCompareImages(t *testing.T) {
	a := image.NewNRGBA(image.Rect(0, 0, 32, 16))
	for i := range a.Pix {
		a.Pix[i] = uint8(i * 7)
	}
	b := image.NewNRGBA(a.Rect)
	copy(b.Pix, a.Pix)
	if d := compareImages(a, b); d.changed != 0 || d.ssim < 0.9999 {
		t.Fatalf("identical: %s", d)
	}
	b.Pix[0] += 200
	b.Pix[4*40+1] += 2
	d := compareImages(a, b)
	if d.changed != 2 || d.differing != 1 || d.maxDelta != 200 {
		t.Fatalf("got %s", d)
	}
	for i := range b.Pix {
		b.Pix[i] = 255 - a.Pix[i]
	}
	if d := compareImages(a, b); d.ssim > 0.5 {
		t.Fatalf("inverted image SSIM %.3f", d.ssim)
	}
}

func TestRunWritesPNG(t *testing.T) {
	out := filepath.Join(t.TempDir(), "x.png")
	if err := run([]string{"-backend", pngBackend, "-width", "96", "-height", "54", "-out", out}); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(out)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	cfg, err := png.DecodeConfig(f)
	if err != nil || cfg.Width != 96 || cfg.Height != 54 {
		t.Fatalf("PNG %+v, %v", cfg, err)
	}
	err = run([]string{"-backend", "nope"})
	if pngBackend == "null" {
		if err == nil || !strings.Contains(err.Error(), "only the null backend") {
			t.Fatalf("expected null-only backend rejection, got %v", err)
		}
	} else if !errors.Is(err, gfx.ErrUnknownBackend) {
		t.Fatalf("unknown backend: %v", err)
	}
}

// Pipelines requested in the background are built on another goroutine
// while frames render, and swapped in once ready: no in-frame compile.
func TestBackgroundPipelineBuild(t *testing.T) {
	app := core.NewApp(headless.DevicePlugin(headless.Options{Backend: gfx.BackendSoftware}),
		render.NewPlugin(render.Config{Logger: slog.New(&countingHandler{})}))
	if err := app.Start(); err != nil {
		if errors.Is(err, gfx.ErrNoAdapter) {
			t.Skip(err)
		}
		t.Fatal(err)
	}
	r := app.MustResource[gfx.Renderer]()
	p, err := headless.CubesScene(app, r.(*render.Renderer), 64, 36)
	if err != nil {
		t.Fatal(err)
	}
	pc := r.Pipelines()
	keys := r.(*render.Renderer).BuiltinKeys() // every pass's pipelines
	pc.Request(keys...)
	deadline := time.Now().Add(30 * time.Second)
	for !pc.Settled() {
		if time.Now().After(deadline) {
			t.Fatal("background builds did not finish")
		}
		// The opaque pass skips nothing here: it would compile in the frame
		// if the build were not done, so only render once settled.
		time.Sleep(5 * time.Millisecond)
	}
	if err := r.Render(p); err != nil {
		t.Fatal(err)
	}
	s := pc.Stats()
	if s.Background < uint64(len(keys)) || s.Prewarmed != 0 || s.InFrame != 0 || s.Failed != 0 {
		t.Fatalf("pipeline stats %+v", s)
	}
	if err := app.Shutdown(); err != nil {
		t.Fatal(err)
	}
}

// TestOcclusionCulling draws the walls scene from in front of the wall,
// then once from behind it, where what the wall hid last frame is in view:
// with occlusion culling the second frame must be the image without (the
// first phase leaves those meshlets out; the second must add them).
func TestOcclusionCulling(t *testing.T) {
	skipUnderRace(t)
	draw := func(t *testing.T, b gfx.Backend, occ bool) []byte {
		var out []byte
		_, err := headless.RenderScene(headless.Options{Backend: b, Width: m2Width, Height: m2Height, Scene: "walls-light",
			NoOcclusion: !occ, Logger: slog.New(slog.DiscardHandler),
			Render: func(r *render.Renderer, p *gfx.FramePacket, img *image.NRGBA) error {
				if err := headless.RenderSettled(r, p, img.Pix); err != nil {
					return err
				}
				p.Views[0] = headless.Camera(m2Width, m2Height, mgl32.Vec3{1, 1.6, -9}, mgl32.Vec3{-4, 0.8, -30}, 60)
				if err := r.Render(p); err != nil {
					return err
				}
				if err := r.ReadView(0, img.Pix); err != nil {
					return err
				}
				out = slices.Clone(img.Pix)
				return nil
			}})
		if errors.Is(err, gfx.ErrNoAdapter) {
			t.Skipf("no %s adapter: %v", b, err)
		}
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	for _, b := range goldenBackends(t) {
		t.Run(string(b), func(t *testing.T) {
			on, off := draw(t, b, true), draw(t, b, false)
			if !bytes.Equal(on, off) {
				img := func(p []byte) *image.NRGBA {
					return &image.NRGBA{Pix: p, Stride: 4 * m2Width, Rect: image.Rect(0, 0, m2Width, m2Height)}
				}
				d := compareImages(img(on), img(off))
				out := t.TempDir()
				writePNG(t, filepath.Join(out, "occlusion-on.png"), img(on))
				writePNG(t, filepath.Join(out, "occlusion-off.png"), img(off))
				t.Fatalf("occlusion culling changed the image: %+v; images in %s", d, out)
			}
		})
	}
}

// TestGoldenTargetBuckets: render targets are allocated in 64-pixel
// buckets and every pass draws the view's part of them (§15.11, edge case
// 129). The lighting scene, with SSAO, contact shadows and its bloom
// turned up to half the image (so a tap that strays into a target's
// unused border would show), is drawn at 300x173, inside a 320x192
// bucket, and must match the same view drawn into targets of its exact
// size; and again inside the 448x256 bucket a larger frame left (a
// shrink not yet given back). The M3 golden's size inside such a bucket
// must still match its golden.
func TestGoldenTargetBuckets(t *testing.T) {
	skipUnderRace(t)
	const w, h = 300, 173
	glow := func(p *gfx.FramePacket) { p.Environment.Bloom = 0.5 }
	// strong draws the scene with strong bloom.
	strong := func(r *render.Renderer, p *gfx.FramePacket, img *image.NRGBA) error {
		glow(p)
		return headless.RenderSettled(r, p, img.Pix)
	}
	// big draws the view at 400x240 (a 448x256 bucket) first, then at its
	// own size, still inside those targets: shrinking is debounced.
	big := func(r *render.Renderer, p *gfx.FramePacket, img *image.NRGBA) error {
		small := p.Views[0]
		v := &p.Views[0]
		v.Width, v.Height = 400, 240
		v.Proj = gfx.PerspectiveReverseZ(mgl32.DegToRad(55), 400.0/240, 0.05)
		if err := headless.RenderSettled(r, p, make([]byte, 400*240*4)); err != nil {
			return err
		}
		p.Views[0] = small
		if err := headless.RenderSettled(r, p, img.Pix); err != nil {
			return err
		}
		if bw, bh := r.TargetSize(0); bw != 448 || bh != 256 {
			return fmt.Errorf("the small frame was drawn in targets of %dx%d, want the larger 448x256", bw, bh)
		}
		return nil
	}
	bigStrong := func(r *render.Renderer, p *gfx.FramePacket, img *image.NRGBA) error {
		glow(p)
		return big(r, p, img)
	}
	// compare holds the two images to the golden tolerance, and, as they
	// come from the same backend, every channel to bucketMaxDelta: only
	// the targets' size differs (the software rasterizer clips triangles
	// to it, which moves a few values by 1). A stray tap into the AO map's
	// cleared border moves the edge pixels by 5.
	const bucketMaxDelta = 2
	compare := func(t *testing.T, what string, ref, img *image.NRGBA) {
		t.Helper()
		d := compareImages(ref, img)
		t.Logf("%s: %s", what, d)
		if allowed := int(maxDiffering * float64(len(img.Pix)/4)); d.differing > allowed || d.ssim < minSSIM || d.maxDelta > bucketMaxDelta {
			out := t.TempDir()
			writePNG(t, filepath.Join(out, "ref.png"), ref)
			writePNG(t, filepath.Join(out, "bucketed.png"), img)
			t.Fatalf("%s differs: %s; images in %s", what, d, out)
		}
	}
	for _, b := range goldenBackends(t) {
		t.Run(string(b), func(t *testing.T) {
			exact := renderGolden(t, b, goldenCase{scene: "lighting", width: w, height: h, bucket: 1, render: strong})
			if exact == nil {
				return
			}
			bucketed := renderGolden(t, b, goldenCase{scene: "lighting", width: w, height: h, render: strong})
			compare(t, "300x173 in a 320x192 bucket vs exact targets", exact.Image, bucketed.Image)
			larger := renderGolden(t, b, goldenCase{scene: "lighting", width: w, height: h, render: bigStrong})
			compare(t, "300x173 in a 448x256 bucket vs exact targets", exact.Image, larger.Image)
			res := renderGolden(t, b, goldenCase{scene: "lighting", width: m2Width, height: m2Height, render: big})
			checkGolden(t, b, "m3-lighting", res.Image)
		})
	}
}
