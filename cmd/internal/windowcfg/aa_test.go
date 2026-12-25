package windowcfg

import (
	"flag"
	"io"
	"testing"

	"github.com/trogonengine/trogon/render"
)

func TestAntiAliasing(t *testing.T) {
	for _, initial := range []string{"off", "auto", "saved setting"} {
		fs := flag.NewFlagSet("render", flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		got := AntiAliasing(fs, initial)
		if *got != "" {
			t.Fatal("unexpected default", *got)
		}
		for _, mode := range []string{"off", "fxaa", "auto", "msaa4x"} {
			if err := fs.Parse([]string{"-aa=" + mode}); err != nil || string(*got) != mode {
				t.Fatal(mode, err, *got)
			}
		}
		if err := fs.Parse([]string{"-aa=bad"}); err == nil || *got != render.AAMSAA4x {
			t.Fatal("invalid override accepted")
		}
	}
}
