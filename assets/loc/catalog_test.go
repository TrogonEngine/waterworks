package loc_test

import (
	"testing"

	"github.com/trogonengine/trogon/plugins/text"
	"github.com/trogonengine/waterworks/assets/loc"
)

func TestGameMessages(t *testing.T) {
	c, err := text.Load(loc.Files, "pt-BR", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := c.Format("hud.pumps", 1200, nil); got != "1.200 bombas ligadas" {
		t.Fatal(got)
	}
	if got := c.Format("hud.carry", 0, map[string]string{"item": "{count}"}); got != "Carregando {count}" {
		t.Fatal(got)
	}
	c, err = text.Load(loc.Files, "en", true, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := c.Format("menu.new", 0, nil); got != "[New game~~~~]" {
		t.Fatal(got)
	}
}
