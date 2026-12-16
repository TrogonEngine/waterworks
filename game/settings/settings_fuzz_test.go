package settings

import (
	"os"
	"path/filepath"
	"testing"
)

// FuzzSettings: settings.json is a file players edit and share (§15.15,
// §15.19). No content may panic; what loads keeps every field in range;
// a file over the 1 MiB limits-table entry is never read whole.
func FuzzSettings(f *testing.F) {
	f.Add([]byte(`{"version":1,"master":0.5,"ui_scale":1.25,"language":"pt-BR","preset":"High"}`))
	f.Add([]byte(`{"version":1,"sensitivity":1e39,"master":-1,"anti_aliasing":7}`))
	f.Add([]byte(`{"version":99}`))
	f.Add([]byte(`{"version":"1"}`))
	f.Add([]byte(`not json`))
	f.Add([]byte{})
	f.Fuzz(func(t *testing.T, b []byte) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "settings.json"), b, 0o600); err != nil {
			t.Fatal(err)
		}
		p, _, err := Load(dir, Defaults("en"))
		if err != nil {
			return
		}
		for _, v := range []float32{p.Master, p.Music, p.SFX, p.Voice, p.UI} {
			if !(v >= 0 && v <= 1) {
				t.Fatalf("gain %v", v)
			}
		}
		if !(p.Sensitivity > 0 && p.Sensitivity <= 10) || (p.UIScale != 1 && p.UIScale != 1.25 && p.UIScale != 1.5) {
			t.Fatalf("loaded %+v", p)
		}
	})
}
