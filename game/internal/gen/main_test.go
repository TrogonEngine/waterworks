package main

import (
	"bytes"
	"os"
	"testing"
)

func TestGeneratorStableUUIDs(t *testing.T) {
	data := []byte(`{"world":"edit:sluice","commands":[{"op":"spawn","name":"landing","components":{"world.transform":{"position":[1,0,0]}}}]}`)
	first, err := compile(data)
	if err != nil {
		t.Fatal(err)
	}
	second, err := compile(data)
	if err != nil || !bytes.Equal(first, second) {
		t.Fatal("unstable scene", err)
	}
	moved, err := compile(bytes.Replace(data, []byte("[1,"), []byte("[2,"), 1))
	id := []byte(namedID("edit:sluice", "landing").String())
	if err != nil || bytes.Equal(moved, first) || !bytes.Contains(first, id) || !bytes.Contains(moved, id) {
		t.Fatal("pose changed identity", err)
	}
	if namedID("edit:pumps", "landing") == namedID("edit:sluice", "landing") {
		t.Fatal("rooms share identity")
	}
}

func TestEntryBatchSnapshot(t *testing.T) {
	input, err := os.ReadFile("../../rooms/room1.batch.json")
	if err != nil {
		t.Fatal(err)
	}
	got, err := compile(input)
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("../../rooms/generated/room1.scene")
	if err != nil || !bytes.Equal(got, want) {
		t.Fatal("run go generate ./game/...", err)
	}
	if !bytes.Contains(got, []byte("90680fe6-2123-4639-9ba0-644a5aa956c8")) {
		t.Fatal("lost published root")
	}
}

func TestEntryDeltaSnapshot(t *testing.T) {
	read := func(path string) []byte {
		t.Helper()
		data, err := os.ReadFile("../../rooms/" + path)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	base, delta := read("room1.batch.json"), read("room1.m3.batch.json")
	got, err := compile(base, delta)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, read("generated/room1.m3.scene")) || bytes.Count(got, []byte(`"id":`)) != 19 {
		t.Fatal("regenerate the composed entry scene")
	}
	other := bytes.Replace(delta, []byte("edit:room1"), []byte("edit:elsewhere"), 1)
	for name, inputs := range map[string][][]byte{
		"missing base":        {delta},
		"wrong world":         {base, other},
		"duplicate additions": {base, delta, delta},
	} {
		if _, err := compile(inputs...); err == nil {
			t.Errorf("accepted %s", name)
		}
	}
}
