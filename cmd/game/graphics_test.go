package main

import (
	"testing"

	"github.com/trogonengine/trogon/render"
	"github.com/trogonengine/trogon/render/null"
)

func TestAdvancedGraphicsRendererSettings(t *testing.T) {
	d := null.New(null.Config{})
	defer d.Close()
	r, err := render.New(d, render.Config{ShadowSize: 64, ProbeSize: 16})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	g := newNullGame(t, "en")
	g.step()
	g.row("menu.settings")
	g.row("settings.graphics")
	for i, key := range []string{"video.hardware", "video.geometry", "video.virtual"} {
		g.row(key)
		if err := g.applyVideo(r); err != nil {
			t.Fatal(err)
		}
		rays, geometry, textures := r.GraphicsFeatures()
		if !rays || geometry != (i >= 1) || textures != (i >= 2) {
			t.Fatal(key, rays, geometry, textures)
		}
	}
	g.menu.Discard(&g.prefs)
	if err := g.applyVideo(r); err != nil {
		t.Fatal(err)
	}
	if rays, geometry, textures := r.GraphicsFeatures(); rays || geometry || textures {
		t.Fatal("trial remained active")
	}
}

func TestVideoRendererReplacement(t *testing.T) {
	g := newNullGame(t, "en")
	g.prefs.AntiAliasing = "fxaa"
	g.prefs.HardwareRayQueries, g.prefs.GeometryStreaming, g.prefs.VirtualTextures = true, true, true
	for i := range 2 {
		d := null.New(null.Config{})
		defer d.Close()
		r, err := render.New(d, render.Config{ShadowSize: 64, ProbeSize: 16})
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		if err = g.applyVideo(r); err != nil {
			t.Fatal(err)
		}
		if rays, geo, vt := r.GraphicsFeatures(); !rays || !geo || !vt || r.AntiAliasing() != render.AAFXAA {
			t.Fatalf("renderer %d did not receive settings", i)
		}
	}
}
