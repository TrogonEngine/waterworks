package main

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// The gates of §15.17 and decision 0007, which names no numbers: these
// were chosen from measurements. The load is a release build from an
// empty cache at 25 Mbit/s and 40 ms, up to a menu that answers.
const (
	maxColdLoadMs = 10_000
	maxWarmLoadMs = 5_000
	maxCompressed = 10 << 20
	heapBudget    = 256 << 20 // cmd/game/main_js.go
)

// TestBrowser plays rooms 1 to 3 in Chromium: sound after the first
// gesture, the route with real frames, a save that survives a reload, the
// previous save when that one is damaged, a fake gamepad from the menu to
// its disconnect, and the gates above.
//
// It needs node and Playwright with its Chromium (NODE_PATH names the
// directory Playwright is in), so it runs on request only:
// GOD3_TEST_BROWSER=1 draws with Chromium's software adapter and no
// display; GOD3_TEST_BROWSER=gpu uses the machine's GPU and an X11 display.
func TestBrowser(t *testing.T) {
	mode := os.Getenv("GOD3_TEST_BROWSER")
	if mode == "" {
		t.Skip("set GOD3_TEST_BROWSER=1 to test in a browser")
	}
	root := filepath.Join("..", "..")
	serve := func(tags string) (string, site) {
		dir := t.TempDir()
		s, err := build(t.Context(), root, dir, tags)
		if err != nil {
			t.Fatal(err)
		}
		srv := httptest.NewServer(handler(dir))
		t.Cleanup(srv.Close)
		return srv.URL, s
	}
	dev, _ := serve("dev")
	release, s := serve("")
	shots := os.Getenv("GOD3_TEST_BROWSER_SHOTS")
	if shots == "" {
		shots = t.TempDir()
	}
	cmd := exec.CommandContext(t.Context(), "node", filepath.Join("testdata", "browser.js"), dev, release, mode,
		filepath.Join(root, "testdata", "scenarios", "refgame", "slice.json"), shots)
	var out, log bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &log
	err := cmd.Run()
	t.Logf("%s", log.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	var m struct {
		Adapter                                         string
		ColdMs, WarmMs                                  float64
		MenuMemory, RouteMemory, ContinueMemory         int
		RouteHeap, RouteTicks, RouteFrames, PakRequests int
		Underruns                                       int
		RouteSeconds                                    float64
	}
	if err := json.Unmarshal(out.Bytes(), &m); err != nil {
		t.Fatal(err)
	}
	t.Logf("wasm %d bytes, %d compressed; pak %d; %+v", s.Wasm.Size, s.compressed, s.Pak.Size, m)
	if s.compressed > maxCompressed {
		t.Errorf("the wasm is %d bytes compressed, want at most %d", s.compressed, maxCompressed)
	}
	if m.ColdMs <= 0 || m.ColdMs > maxColdLoadMs || m.WarmMs <= 0 || m.WarmMs > maxWarmLoadMs {
		t.Errorf("menu after %.0f ms cold and %.0f ms warm, want at most %d and %d", m.ColdMs, m.WarmMs, maxColdLoadMs, maxWarmLoadMs)
	}
	for _, n := range []int{m.MenuMemory, m.RouteMemory, m.ContinueMemory} {
		if n <= 0 || n > heapBudget {
			t.Errorf("wasm memory of %d bytes, want at most %d", n, heapBudget)
		}
	}
}
