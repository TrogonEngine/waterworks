//go:build linux

package main

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/trogonengine/core/contracts/gfx"
	"github.com/trogonengine/render"
	menu "github.com/trogonengine/waterworks/game/ui"
)

// TestVideoSettingsNeedNoCompile starts the real game with no pipeline
// cache, again with the cache of the first run, and again with a damaged
// one. Each time it walks every anti-aliasing and preset value and the
// effects: once the background builds end, no frame may build a pipeline.
func TestVideoSettingsNeedNoCompile(t *testing.T) {
	backend := os.Getenv("GOD3_TEST_PLATFORM")
	if backend == "" {
		t.Skip("set GOD3_TEST_PLATFORM to x11 or wayland in an isolated display")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	dir := t.TempDir()
	for _, key := range []string{"XDG_CONFIG_HOME", "XDG_STATE_HOME", "XDG_CACHE_HOME", "XDG_DATA_HOME"} {
		t.Setenv(key, filepath.Join(dir, key))
	}
	// Mesa keeps a shader cache of its own below pipelines.
	t.Setenv("MESA_SHADER_CACHE_DIR", filepath.Join(dir, "mesa"))
	run := func(name string) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		type choice struct {
			aa, preset string
			effects    bool
		}
		var choices []choice
		for _, aa := range []string{"off", "fxaa", "msaa4x", "auto"} {
			for _, preset := range []string{"Low", "Default", "High"} {
				choices = append(choices, choice{aa, preset, true}, choice{aa, preset, false})
			}
		}
		started, next := time.Now(), 0
		var after uint64
		var loaded gfx.PipelineStats
		var main time.Duration
		if err := runClient(ctx, []string{"-platform=" + backend}, func(c *client) {
			n := c.window.Stats().Images
			if c.loading != nil || c.menu.Screen() == menu.Play || n < after {
				return
			}
			if main == 0 {
				main = time.Since(started).Round(time.Millisecond)
			}
			r := c.app.MustResource[gfx.Renderer]().(*render.Renderer)
			if next == 0 && !r.Pipelines().Settled() {
				return
			}
			if _, ok := any(r).(interface {
				PrewarmSettings(...gfx.TextureFormat)
			}); !ok {
				t.Log("the pinned renderer cannot prewarm every setting")
				next = len(choices)
				c.app.RequestQuit()
				return
			}
			stats := r.Pipelines().Stats()
			if next == 0 {
				loaded = stats
				t.Logf("%s: main menu after %v, all %d pipelines after %v", name, main, stats.Pipelines, time.Since(started).Round(time.Millisecond))
			}
			if stats.InFrame != loaded.InFrame || stats.Pipelines != loaded.Pipelines || stats.Failed != 0 {
				t.Errorf("%s, setting %d of %d: %+v, after loading %+v", name, next, len(choices), stats, loaded)
				next = len(choices)
			}
			if next == len(choices) {
				c.app.RequestQuit()
				return
			}
			s := choices[next]
			c.prefs.AntiAliasing, c.prefs.Preset = s.aa, s.preset
			c.prefs.Video.Shadows, c.prefs.Video.SSAO, c.prefs.Video.Bloom = s.effects, s.effects, s.effects
			next++
			after = n + 2
		}); err != nil || next < len(choices) {
			t.Fatalf("%s, setting %d: %v", name, next, err)
		}
	}
	run("cold")
	files, err := filepath.Glob(filepath.Join(dir, "XDG_CACHE_HOME", "gogpu", "*", "*", "pipeline.cache"))
	if err != nil || len(files) != 1 {
		t.Fatalf("pipeline caches %v, %v", files, err)
	}
	run("warm")
	if err := os.WriteFile(files[0], []byte("not a pipeline cache"), 0o600); err != nil {
		t.Fatal(err)
	}
	run("damaged")
}
