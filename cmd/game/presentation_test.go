package main

import (
	"errors"
	"image"
	"testing"

	"github.com/trogonengine/trogon/core/contracts/ui"
	toolkit "github.com/trogonengine/trogon/editor/ui"
)

// Capture both passes without a GPU. Offset the panel so passing window
// coordinates straight to the host would miss the first control.
type captureCanvas struct {
	panel, hud *image.RGBA
	scale      float32
	fade       uint8
	err        error
}

func (s *captureCanvas) DrawPanelAtScale(img *image.RGBA, scale float32) error {
	s.panel, s.scale = img, scale
	return s.err
}

func (s *captureCanvas) PanelPointAtScale(img *image.RGBA, x, y, scale float32) (float32, float32) {
	if img == nil || img != s.panel || scale != s.scale {
		return -1, -1
	}
	return x - 500, y - 200
}

func (s *captureCanvas) SetSurfaceHUDFade(img *image.RGBA, scale float32, fade uint8) error {
	s.hud, s.scale, s.fade = img, scale, fade
	return s.err
}

func TestScreenPresentation(t *testing.T) {
	g := newNullGame(t, "en")
	g.step()
	canvas := &captureCanvas{}
	g.drawUI(canvas)
	if canvas.panel != nil || g.hitPanel(canvas, 550, 290) != -1 {
		t.Fatal("null host produced pixels or took a click")
	}
	g.panel = &toolkit.Host{}
	g.drawUI(canvas)
	row := g.hitPanel(canvas, 550, 290)
	if canvas.panel == nil || g.host.Panel.Action(row) != "menu.new" || g.hitPanel(canvas, 499, 290) != -1 {
		t.Fatal("hit did not map to the presented action", row)
	}

	// Keep the previous panel cached while an independent HUD is shown.
	g.screen = ui.Packet{Objective: g.hud.ID("hud.breaker"), Fade: 87}
	if g.hitPanel(canvas, 550, 290) != -1 {
		t.Fatal("cached menu captured a HUD click")
	}
	canvas.panel = nil
	g.drawHUD(canvas)
	g.drawUI(canvas)
	if canvas.hud == nil || canvas.fade != 87 || canvas.panel != nil {
		t.Fatal("HUD did not remain a passive layer")
	}
	canvas.err = errors.New("presentation failed")
	g.drawHUD(canvas)
	if g.err != canvas.err || !g.app.QuitRequested() {
		t.Fatal("HUD submission failure not propagated")
	}
}
