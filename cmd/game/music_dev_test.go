//go:build dev

package main

import (
	"flag"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/trogonengine/trogon/core"
	a "github.com/trogonengine/trogon/core/contracts/audio"
	audio "github.com/trogonengine/trogon/mixer"
)

func TestDevMusic(t *testing.T) {
	data, err := os.ReadFile("testdata/music.ogg")
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "sample.ogg")
	if err := os.WriteFile(file, data, 0600); err != nil {
		t.Fatal(err)
	}
	for _, loop := range []bool{false, true} {
		if loop {
			const meta = `{"schema_version":1,"guid":"0b5c3f6e-8a7d-4c1b-9e2f-3a4b5c6d7e8f","importer":"ogg","settings":{"loop_start":480,"loop_end":11760}}`
			if err := os.WriteFile(file+".meta", []byte(meta), 0600); err != nil {
				t.Fatal(err)
			}
		}
		g := core.NewTaskGroup(t.Context(), "test", nil)
		var d development
		tr := &traversal{}
		d.bench.traversal = tr
		fs := flag.NewFlagSet("game", flag.ContinueOnError)
		d.flags(fs)
		if err := fs.Parse([]string{"-music", file}); err != nil {
			t.Fatal(err)
		}
		if err := d.startMusic(g); err != nil {
			t.Fatal(err)
		}
		select {
		case <-d.musicReady:
		case <-time.After(3 * time.Second):
			t.Fatal("decoder failed to prebuffer")
		}
		m := audio.New(a.Format{Rate: 48000, Channels: 2}, 1)
		for i := range audio.Capacity {
			m.Submit(a.Command{Kind: a.Stop, ID: uint32(i + 100)})
		}
		d.playMusic(m)
		if d.pendingMusic == nil {
			t.Fatal("lost music on a full queue")
		}
		m.Render(nil)
		d.playMusic(m)
		if d.pendingMusic != nil || m.Dropped() != 1 {
			t.Fatal("failed to retry music")
		}
		d.playMusic(m)
		b := make([]float32, 2*16000)
		m.Render(b)
		metrics := make(map[string]int64)
		tr.metrics(metrics)
		want := int64(12000)
		if loop {
			want = 16000
		}
		if metrics["music_frames_at_end"] != want || metrics["music_rate_hz"] != 48000 {
			t.Fatal("unexpected source frame count", loop, metrics)
		}
		power := func(samples []float32) float64 {
			var total float64
			for _, s := range samples {
				total += math.Abs(float64(s))
			}
			return total
		}
		if power(b[:24000]) < 1 || (power(b[24000:]) > 1) != loop || m.Starvations() != 0 {
			t.Fatal("incorrect music loop", loop)
		}
		if err := g.Shutdown(time.Second); err != nil {
			t.Fatal(err)
		}
		if !loop {
			if _, err := os.Stat(file + ".meta"); !os.IsNotExist(err) {
				t.Fatal("sidecar created")
			}
		}
	}
}

func TestDevMusicErrors(t *testing.T) {
	d := development{musicPath: "sample.ogg", scenario: "slice.json"}
	if handled, err := d.playback(); !handled || err == nil {
		t.Fatal("headless accepted music")
	}
	path := filepath.Join(t.TempDir(), "song.ogg")
	if err := os.WriteFile(path, []byte("bad"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path+".meta", []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := musicLoop(path); err == nil {
		t.Fatal("invalid sidecar")
	}
}
