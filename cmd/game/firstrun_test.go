package main

import (
	"testing"
	"time"

	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/text"
	"github.com/trogonengine/waterworks/game/input"
	"github.com/trogonengine/waterworks/game/settings"
)

func TestFirstRunDefaults(t *testing.T) {
	for lang, want := range map[string]string{"pt_BR.UTF-8": "pt-BR", "en_GB.UTF-8": "en", "ja_JP.UTF-8": "en", "": "en"} {
		locale := text.FirstRunLocale(func(key string) string {
			if key == "LANG" {
				return lang
			}
			return ""
		}, "en", "pt-BR")
		p, backup, err := settings.Load(t.TempDir(), settings.Defaults(locale))
		if err != nil || backup != "" {
			t.Fatal(err, backup)
		}
		if p.Language != want {
			t.Errorf("LANG=%s starts in %s, want %s", lang, p.Language, want)
		}
		if p.Fullscreen || !p.VSync || p.UIScale != 1 || p.Bindings != input.DefaultBindings() || !p.Captions {
			t.Errorf("unexpected defaults %+v", p)
		}
	}
}

func TestFirstRunPresetSelection(t *testing.T) {
	good := gfx.Caps{DeviceType: gfx.DeviceDiscreteGPU, Limits: gfx.BaselineLimits()}
	weak := good
	weak.Limits.MaxTextureDimension2D /= 2
	cpu := good
	cpu.DeviceType = gfx.DeviceCPU
	integrated := func(name string) gfx.Caps {
		c := good
		c.DeviceType, c.Adapter = gfx.DeviceIntegratedGPU, name
		return c
	}
	for _, tc := range []struct {
		name string
		caps gfx.Caps
		want string
	}{{"discrete", good, "Default"}, {"below baseline", weak, "Low"}, {"software", cpu, "Low"},
		{"UHD 770", integrated("Intel(R) UHD Graphics 770 (ADL-S GT1)"), "Low"},
		{"HD 630", integrated("Intel(R) HD Graphics 630"), "Low"},
		{"Iris Xe", integrated("Intel(R) Iris(R) Xe Graphics (TGL GT2)"), "Default"},
		{"Radeon 680M", integrated("AMD Radeon 680M (RADV REMBRANDT)"), "Default"}} {
		if got := firstPreset(tc.caps); got != tc.want {
			t.Errorf("%s starts on %s, want %s", tc.name, got, tc.want)
		}
	}
}

func TestSustainedDropWarns(t *testing.T) {
	const frame = time.Second / 60
	run := func(w *slowWatch, seconds int, lostPerFrame time.Duration, playing bool) (warnings int) {
		dropped := w.dropped
		for range seconds * 60 {
			dropped += lostPerFrame
			if w.observe(frame-lostPerFrame, dropped, playing) {
				warnings++
			}
		}
		return warnings
	}
	var w slowWatch
	if run(&w, 30, frame/20, true) != 0 {
		t.Fatal("warned at 5%")
	}
	if run(&w, 30, frame/5, false) != 0 {
		t.Fatal("warned in a menu")
	}
	if w.observe(frame, w.dropped+8*time.Hour, true) || run(&w, 30, 0, true) != 0 {
		t.Fatal("warned about a night asleep")
	}
	if got := run(&w, 60, frame/5, true); got != 1 {
		t.Fatalf("%d warnings at 20%%, want one a launch", got)
	}
}
