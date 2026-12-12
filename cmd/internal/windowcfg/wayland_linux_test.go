package windowcfg

import (
	"os"
	"testing"
)

func TestWaylandFrameCallback(t *testing.T) {
	for _, tc := range []struct {
		name, display, override, want string
		unset, set                    bool
	}{
		{"native", "wayland-3", "", "0", true, true},
		{"x11", "", "", "", true, false},
		{"explicit", "wayland-3", "1", "1", false, true},
		{"explicit empty", "wayland-3", "", "", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("WAYLAND_DISPLAY", tc.display)
			t.Setenv(callback, tc.override)
			if tc.unset {
				if err := os.Unsetenv(callback); err != nil {
					t.Fatal(err)
				}
			}
			for range 2 {
				if err := Prepare(); err != nil {
					t.Fatal(err)
				}
				if got, set := os.LookupEnv(callback); got != tc.want || set != tc.set {
					t.Fatalf("got (%q, %t), want (%q, %t)", got, set, tc.want, tc.set)
				}
			}
		})
	}
}
