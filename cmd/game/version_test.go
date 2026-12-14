package main

import "testing"

func TestMenuBuildLabel(t *testing.T) {
	g := newNullGame(t, "en")
	g.buildLabel = "1234567890ab"
	g.step()
	if g.host.Panel.Subtitle != g.buildLabel {
		t.Fatal(g.host.Panel.Subtitle)
	}
}
