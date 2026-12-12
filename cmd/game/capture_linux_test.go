//go:build linux && dev

package main

import (
	"context"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"
	"time"
)

// Use a separate process for each locale. The child uses one fresh X
// server without a window manager, at the size of the game's client area.
func runInXvfb(t *testing.T, child, name, locale, test string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 110*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "xvfb-run", "-a", "-s", "-screen 0 1280x720x24 -nolisten tcp",
		os.Args[0], "-test.v", "-test.run=^"+regexp.QuoteMeta(test)+"$", "-test.timeout=100s")
	cmd.Env = append(os.Environ(), child+"="+name, "WAYLAND_DISPLAY=", "GOGPU_GRAPHICS_API=vulkan",
		"LC_ALL="+strings.ReplaceAll(locale, "-", "_")+".UTF-8")
	out, err := cmd.CombinedOutput()
	t.Logf("%s", out)
	if err != nil {
		t.Fatal(err)
	}
}

// Capture the composited image on the disposable Xvfb display.
func captureX11(ctx context.Context) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, "import", "-window", "root", "-depth", "8", "png:-").Output()
}
