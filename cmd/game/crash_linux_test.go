package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	diag "github.com/trogonengine/trogon/diagnostics"
	menu "github.com/trogonengine/waterworks/game/ui"
)

const crashWindowEnv = "WATERWORKS_CRASH_WINDOW"

// TestCrashWindowChild runs the whole client and breaks it at the main
// menu.
func TestCrashWindowChild(t *testing.T) {
	mode := os.Getenv(crashWindowEnv)
	if mode == "" {
		t.Skip("child of TestCrashWindow")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	err := runClient(ctx, []string{"-platform=x11", "-preset=Low"}, func(c *client) {
		// The software driver's notice may already cover the main menu.
		if screen := c.menu.Screen(); c.window.Stats().Images < 3 || c.loading != nil || screen != menu.Main && screen != menu.Notice {
			return
		}
		switch mode {
		case "update":
			panic("boom in " + os.Getenv("HOME"))
		case "draw":
			c.panel = nil // drawUI uses it on the render thread
		case "lost":
			c.window.SimulateDeviceLoss()
		case "fail":
			c.fail(errors.New("no room behind the door"))
		case "quit":
			c.app.RequestQuit()
		}
	})
	if (err != nil) != (mode == "lost" || mode == "fail") {
		t.Fatal(err)
	}
}

// TestCrashWindow: the folder is as complete when the panic unwinds
// through the window's loop, which releases the GPU and shuts the app down
// on the way, and when the render thread panics.
func TestCrashWindow(t *testing.T) {
	if testing.Short() {
		t.Skip("opens windows on a virtual display")
	}
	icd := "/usr/share/vulkan/icd.d/lvp_icd." + map[string]string{"amd64": "x86_64", "arm64": "aarch64"}[runtime.GOARCH] + ".json"
	if _, err := os.Stat(icd); err != nil {
		t.Skip("needs Mesa's lavapipe")
	}
	if _, err := exec.LookPath("xvfb-run"); err != nil {
		t.Skip("needs xvfb-run")
	}
	for _, tc := range []struct {
		mode, kind, report string
		code               int
	}{
		{"update", "crash", "panic: boom in ~", crashExit},
		{"draw", "crash", "panic: runtime error: invalid memory address", crashExit},
		{"lost", "error", "GPU device lost", 0},
		{"fail", "error", "no room behind the door", 0},
		{"quit", "", "", 0},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			p := newPlayer(t)
			cmd := exec.CommandContext(t.Context(), "xvfb-run", "-a", "-s", "-screen 0 1280x720x24 -nolisten tcp",
				os.Args[0], "-test.run=^TestCrashWindowChild$")
			cmd.Env = append(p.env(), crashWindowEnv+"="+tc.mode, "WAYLAND_DISPLAY=", "GOGPU_GRAPHICS_API=vulkan", "VK_DRIVER_FILES="+icd)
			out, err := cmd.CombinedOutput()
			if code := cmd.ProcessState.ExitCode(); code != tc.code {
				t.Fatalf("exit %d, want %d: %v\n%.3000s", code, tc.code, err, out)
			}
			if tc.kind == "" {
				if all := p.folders(t); len(all) != 0 {
					t.Fatalf("a clean quit left %v", all)
				}
				if b, err := os.ReadFile(filepath.Join(p.state, "waterworks.log")); err != nil || len(b) == 0 {
					t.Fatalf("log: %v", err)
				}
				return
			}
			if tc.mode == "draw" {
				// Before the crash is reported, the window waits for the GPU.
				// The software driver may still be compiling shaders then, for
				// longer than the hang limit, and that leaves a true report.
				for _, dir := range p.folders(t) {
					if strings.HasPrefix(filepath.Base(dir), "hang-") {
						t.Logf("the GPU wait passed the hang limit: %s", filepath.Base(dir))
						if err := os.RemoveAll(dir); err != nil {
							t.Fatal(err)
						}
					}
				}
			}
			files := p.folder(t, tc.kind)
			wantFiles(t, files, map[string]string{
				diag.BundleReport: tc.report, diag.BundleBuild: "version ", diag.BundleLogTail: "window: started",
				diag.BundleReplayHeader: `"Seed": 1`, diag.BundleTrace: "go 1.",
			})
			if tc.mode == "draw" {
				// The report has the window's goroutine, which panics
				// again with the render thread's value.
				wantFiles(t, files, map[string]string{diag.BundleLogTail: "cmd/game.(*client).drawUI"})
			}
			p.leaks(t, files)
		})
	}
}
