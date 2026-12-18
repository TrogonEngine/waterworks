package main

import (
	"bytes"
	"os"
	"testing"
	"uuid"

	"github.com/trogonengine/waterworks/game/rooms"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
)

// Edit the authored content, keeping the same save schema and prefab GUIDs.
// The selected bottle's visible name and the existence of an unrelated
// room must have no bearing on whether the Keeper still has that item.
func TestCampaignContentChange(t *testing.T) {
	original := newNullGame(t, "en")
	record := session.Progress{Powered: true, Pumps: true, Bottle: original.sim.SampleID()}
	if err := original.sim.Continue(record); err != nil {
		t.Fatal(err)
	}
	files := campaignFiles{dir: t.TempDir()}
	if err := files.save(original.sim.Progress()); err != nil {
		t.Fatal(err)
	}
	source := os.DirFS("../../game/rooms")
	old, err := os.ReadFile("../../game/rooms/shelf.prefab")
	if err != nil {
		t.Fatal(err)
	}
	edited := bytes.Replace(old, []byte(`"bottle 47"`), []byte(`"Water sample"`), 1)
	level := rooms.Level()
	withoutMaps := bytes.Replace(level, []byte(`"5482e223-ec7b-5e38-8dac-5937f7a53188",`), nil, 1)
	if bytes.Equal(old, edited) || bytes.Equal(level, withoutMaps) {
		t.Fatal("fixture did not change")
	}
	b, err := rooms.ResolveEdits(withoutMaps, source, map[string][]byte{"shelf.prefab": edited})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range b.RoomFiles {
		if name == "maps.scene" {
			t.Fatal("room still linked")
		}
	}
	revised, err := session.NewLevel(42, settings.Defaults("en"), b)
	if err != nil {
		t.Fatal(err)
	}
	defer revised.Close()
	if revised.Header().PakHash == original.sim.Header().PakHash {
		t.Fatal("unchanged level")
	}
	stock := revised.Inventory()
	if stock == nil || *stock != *original.sim.Inventory() {
		t.Fatal("renaming changed inventory addresses, transforms or colors")
	}
	seen := map[uuid.UUID]bool{}
	for i := range stock.Bottles {
		for j := range stock.Bottles[i] {
			for _, item := range stock.Bottles[i][j] {
				if item.ID == (uuid.UUID{}) || seen[item.ID] {
					t.Fatal("missing or duplicated bottle", item.ID)
				}
				seen[item.ID] = true
			}
		}
	}
	after := campaignFiles{dir: files.dir}
	if recovered, err := after.load(revised); err != nil || recovered {
		t.Fatal(recovered, err)
	}
	if err := revised.Continue(after.last.Game); err != nil {
		t.Fatal(err)
	}
	if revised.Carried() != 0 || revised.SampleID() != record.Bottle || revised.Shelved(0) ||
		revised.Position() != original.sim.Position() {
		t.Fatalf("changed player or item %v", revised.Progress())
	}
	t.Logf("maps.scene removed, Water sample %s kept in hand at %v", revised.SampleID(), revised.Position())
}
