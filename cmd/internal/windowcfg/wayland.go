// Package windowcfg sets process-local display defaults before opening a window.
package windowcfg

import (
	"os"
	"runtime"
)

const callback = "GOGPU_WAYLAND_FRAME_CALLBACK"

// Prepare runs after choosing the platform. On virtual KWin with NVIDIA
// Vulkan, gogpu v0.56 can leave its Wayland frame callback pending forever.
// Let swapchain vsync pace the window. An explicit override always wins.
func Prepare() error {
	if runtime.GOOS != "linux" || os.Getenv("WAYLAND_DISPLAY") == "" {
		return nil
	}
	if _, set := os.LookupEnv(callback); set {
		return nil
	}
	return os.Setenv(callback, "0")
}
