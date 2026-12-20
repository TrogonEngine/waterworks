package settings_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/trogonengine/waterworks/game/settings"
)

func TestSettingsRoundTrip(t *testing.T) {
	dir := t.TempDir()
	d := settings.Defaults("pt-BR")
	p, name, err := settings.Load(dir, d)
	if err != nil || name != "" || p != d {
		t.Fatal(p, name, err)
	}
	p.HardwareRayQueries, p.GeometryStreaming, p.VirtualTextures = true, true, true
	p.UIScale = 1.5
	p.AntiAliasing = "fxaa"
	p.Preset, p.Music, p.Master, p.InvertY = "Low", .25, 0, true
	for range 2 {
		if err = p.Save(dir); err != nil {
			t.Fatal(err)
		}
		got, name, err := settings.Load(dir, settings.Defaults("en"))
		if got != p || name != "" || err != nil {
			t.Fatal(got, name, err)
		}
		p.Preset = "High"
	}
}

func TestSettingsGarbageFallsBack(t *testing.T) {
	dir := t.TempDir()
	d := settings.Defaults("en")
	file := filepath.Join(dir, "settings.json")
	for _, bad := range []string{`{"vers`, `null`, `[]`, `{}`} {
		if err := os.WriteFile(file, []byte(bad), 0600); err != nil {
			t.Fatal(err)
		}
		got, backup, err := settings.Load(dir, d)
		if err != nil || got != d || backup == "" {
			t.Fatal(got, backup, err)
		}
		if b, err := os.ReadFile(backup); err != nil || string(b) != bad {
			t.Fatal(string(b), err)
		}
		if _, err := os.Stat(file); !os.IsNotExist(err) {
			t.Fatal(err)
		}
	}
}

func TestSettingsFieldFallback(t *testing.T) {
	dir := t.TempDir()
	d := settings.Defaults("en")
	file := filepath.Join(dir, "settings.json")
	if err := os.WriteFile(file, []byte(`{"version":1,"master":-1,"language":null,"music":0.2,"voice":"no","preset":"ultra","anti_aliasing":"unknown","invert_y":true,"vsync":null,"sensitivity":0,"ui_scale":1.4}`), 0600); err != nil {
		t.Fatal(err)
	}
	got, backup, err := settings.Load(dir, d)
	d.Music = .2
	d.InvertY = true
	if got != d || backup != "" || err != nil {
		t.Fatal(got, backup, err)
	}
	const future = `{"version":2}`
	if err := os.WriteFile(file, []byte(future), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := settings.Load(dir, d); err == nil {
		t.Fatal("accepted newer version")
	}
	if data, err := os.ReadFile(file); err != nil || string(data) != future {
		t.Fatal(string(data), err)
	}
}
