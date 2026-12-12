package main

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

func TestHubMarkers(t *testing.T) {
	batch, err := os.ReadFile("../../rooms/room3.batch.json")
	if err != nil {
		t.Fatal(err)
	}
	move := func(old, new string) ([]byte, error) {
		t.Helper()
		input := bytes.Replace(batch, []byte(old), []byte(new), 1)
		if bytes.Equal(input, batch) {
			t.Fatalf("mutation missed %q", old)
		}
		snapshot, err := compile(input)
		if err != nil {
			return nil, err
		}
		return hubSource(snapshot)
	}
	for _, tc := range []struct{ old, new, want string }{
		{"[-6, -2, -34.4]", "[-5, -2, -34.4]", "{-5, -2.9, -34.4}"},
		{"[0, -0.225, 0]", "[0, -0.25, 0]", "{-6, -3, -34.4}"},
		{"[-6, -4.5, -31.4]", "[-6.5, -4.5, -31.4]", "{-6.5, -4.5, -31.4}"},
	} {
		got, err := move(tc.old, tc.new)
		if err != nil || !bytes.Contains(got, []byte(tc.want)) {
			t.Fatalf("ignored %q: %v\n%s", tc.new, err, got)
		}
	}
	for _, tc := range []struct{ old, new, want string }{
		{"tender stop 0", "tender stop 7", "missing tender stop 0"},
		{"tender stop 0", "tender stop 1", "duplicate hub name"},
		{"pump loop 1", "broken loop", "missing pump loop 1"},
		{`"parent": "b32d0063-84df-5f5f-a548-30f0b88475b8"`, `"parent": "dbab085b-02e1-5b59-b79e-d55d91dabd4b"`, "must follow pump 0"},
		{"[-6, -4.5, -31.4]", "[-6.1, -4.5, -31.4]", "navigation grid"},
		{"[-6, -4.5, -31.4]", "[-6, -4, -31.4]", "navigation grid"},
		{"[-6, -4.5, -31.4]", "[-6, -4.5, -37.4]", "duplicate or outside"},
		{"[0, -0.225, 0]", "[0, -4, 0]", "duplicate or outside"},
	} {
		if got, err := move(tc.old, tc.new); err == nil || !strings.Contains(err.Error(), tc.want) || got != nil {
			t.Fatalf("wanted %q for %q: %v", tc.want, tc.new, err)
		}
	}
}
