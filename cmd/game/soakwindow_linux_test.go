//go:build linux && dev && !android && (amd64 || arm64)

package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// TestWindowSoak plays the playthrough in a real window and against a
// private sound server for GOD3_TEST_SOAK: a few minutes for a check, 4h
// for a release (with go test -timeout=0). GOD3_TEST_SOAK_UI=1 also checks
// the UI's allocation caps; that stops the world and distorts the timings.
func TestWindowSoak(t *testing.T) {
	length := os.Getenv("GOD3_TEST_SOAK")
	backend := os.Getenv("GOD3_TEST_PLATFORM")
	if length == "" || backend == "" {
		t.Skip("set GOD3_TEST_SOAK to a duration and GOD3_TEST_PLATFORM to x11 or wayland in an isolated display")
	}
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	// libpulse reads its environment when the process starts.
	cmd := exec.CommandContext(t.Context(), exe, "-test.run=^TestPrivateWindowSoak$", "-test.v", "-test.timeout=0")
	cmd.Dir = root
	cmd.Env = []string{
		"PATH=/usr/bin:/bin", "HOME=" + dir, "XDG_RUNTIME_DIR=" + dir,
		"PIPEWIRE_RUNTIME_DIR=" + dir, "PULSE_RUNTIME_PATH=" + dir + "/pulse",
		"PULSE_SERVER=unix:" + dir + "/pulse/native", "PULSE_SINK=god3test",
		"GOD3_SOAK_TEST_ROOT=" + dir, "GOD3_TEST_SOAK=" + length, "GOD3_TEST_PLATFORM=" + backend,
	}
	for _, key := range []string{"DISPLAY", "XAUTHORITY", "WAYLAND_DISPLAY", "VK_DRIVER_FILES", "GOMAXPROCS", "GOD3_TEST_SOAK_UI"} {
		if v, ok := os.LookupEnv(key); ok {
			cmd.Env = append(cmd.Env, key+"="+v)
		}
	}
	log, err := cmd.CombinedOutput()
	t.Log(string(log))
	if err != nil {
		t.Fatal(err)
	}
}

func TestPrivateWindowSoak(t *testing.T) {
	dir := os.Getenv("GOD3_SOAK_TEST_ROOT")
	if dir == "" {
		t.Skip("child of TestWindowSoak")
	}
	if os.Getenv("HOME") != dir || os.Getenv("XDG_RUNTIME_DIR") != dir || os.Getenv("PULSE_SERVER") != "unix:"+dir+"/pulse/native" {
		t.Fatal("expected an isolated audio server")
	}
	length, err := time.ParseDuration(os.Getenv("GOD3_TEST_SOAK"))
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"XDG_CONFIG_HOME", "XDG_STATE_HOME", "XDG_CACHE_HOME", "XDG_DATA_HOME"} {
		t.Setenv(key, filepath.Join(dir, key))
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	// A loaded machine finishes its last loop late.
	ctx, cancel := context.WithTimeout(t.Context(), 2*length+10*time.Minute)
	defer cancel()
	serve, _ := privateAudio(t, ctx, dir)
	defer serve()()
	// A short run plays faster, to fit in the loops that show a trend.
	speed := "-soak-speed=8"
	if length >= time.Hour {
		speed = "-soak-speed=1"
	}
	args := []string{"-platform=" + os.Getenv("GOD3_TEST_PLATFORM"), "-preset=Low", "-soak=" + length.String(), speed}
	if os.Getenv("GOD3_TEST_SOAK_UI") == "1" {
		args = append(args, "-measure-ui")
	}
	if err := runClient(ctx, args, nil); err != nil {
		t.Fatal(err)
	}
}

func TestSoakVerdict(t *testing.T) {
	healthy := func() *windowSoak {
		w := &windowSoak{length: soakFull, cycles: soakFullCycles}
		w.ui.Width = 64
		for i := range 4 {
			w.quarters[i].Width = int64(20 * time.Microsecond)
			w.samples = append(w.samples, soakSample{At: time.Duration(i+1) * time.Hour, Own: 1000, Flat: map[string]int64{
				"heap": 1000 + int64(i), "vram_total": 5000, "vram_other": 0,
			}})
			for range 100 {
				w.quarters[i].Add(int64(10 * time.Millisecond))
			}
		}
		return w
	}
	for _, tc := range []struct {
		name, want string
		fault      func(*windowSoak)
	}{
		{"healthy", "", func(*windowSoak) {}},
		{"heap", "heap moved from 1000 to 1021", func(w *windowSoak) { w.samples[2].Flat["heap"] = 1021 }},
		{"a dip of the heap", "", func(w *windowSoak) { w.samples[2].Flat["heap"] = 970 }},
		{"lost memory", "vram_total moved from 5000 to 4000", func(w *windowSoak) { w.samples[3].Flat["vram_total"] = 4000 }},
		{"a tag that began empty", "vram_other moved from 0 to 1", func(w *windowSoak) { w.samples[1].Flat["vram_other"] = 1 }},
		{"one swing of the driver's memory", "", func(w *windowSoak) { w.samples[2].Own = 1300 }},
		{"a short run's memory", "the process's own memory rose from 1000 to 1151", func(w *windowSoak) { w.samples[3].Own = 1151 }},
		{"a long run's memory", "the process's own memory rose from 1024 to 1144", func(w *windowSoak) {
			first := w.samples[0]
			w.samples = nil
			for i := range 40 {
				first.At, first.Own = time.Duration(i+1)*6*time.Minute, 1000+int64(4*i)+int64(i%2*6)
				w.samples = append(w.samples, first)
			}
		}},
		{"rooms", "499 room cycles", func(w *windowSoak) { w.cycles-- }},
		{"short", "only 2 loops", func(w *windowSoak) { w.samples = w.samples[:2] }},
		{"pacing", "frame p99 rose", func(w *windowSoak) {
			for range 10 {
				w.quarters[3].Add(int64(11 * time.Millisecond))
			}
		}},
		{"UI at rest", "the UI allocates 4160 bytes in the median", func(w *windowSoak) { w.ui.Add(capUIIdleBytes) }},
		{"UI redraws", "the UI allocates 262208 bytes in a redraw", func(w *windowSoak) {
			for range 49 {
				w.ui.Add(0)
			}
			w.ui.Add(capUIRedrawBytes)
		}},
		{"GPU layer", "the GPU layer makes 1201 allocations", func(w *windowSoak) { w.still.frames, w.still.allocs = 2, 2*capGPUAllocs+2 }},
	} {
		w := healthy()
		tc.fault(w)
		got := w.failures()
		if tc.want == "" && len(got) != 0 || tc.want != "" && (len(got) != 1 || !strings.HasPrefix(got[0], tc.want)) {
			t.Errorf("%s: %q", tc.name, got)
		}
	}
}
