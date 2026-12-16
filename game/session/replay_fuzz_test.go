//go:build dev

package session_test

import (
	"bytes"
	"testing"

	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
)

// FuzzReplay: a replay file is shared between players and builds (§15.15),
// so no input may panic, and a stream that verifies must reproduce its own
// recorded hashes. The seeds run on every pull request (tools/check.sh
// runs the dev tests); fuzzing runs nightly with M7.4.
func FuzzReplay(f *testing.F) {
	s, err := session.New(7, settings.Defaults("en"))
	if err != nil {
		f.Fatal(err)
	}
	var data bytes.Buffer
	r, err := s.Record(&data)
	if err != nil {
		f.Fatal(err)
	}
	for i := range 30 {
		if err := r.Step(session.Frame{Tick: uint64(i + 1), Forward: .5, Run: i%2 == 0}); err != nil {
			f.Fatal(err)
		}
	}
	if err := r.Close(); err != nil {
		f.Fatal(err)
	}
	_ = s.Close()
	good := data.Bytes()
	f.Add(good)
	f.Add(good[:len(good)/2])
	f.Add([]byte("GOD3RPLY"))
	f.Add([]byte{})
	f.Fuzz(func(t *testing.T, b []byte) {
		res, err := session.Replay(bytes.NewReader(b))
		if err == nil && res.Ticks > uint64(len(b)) {
			t.Fatalf("%d ticks from %d bytes", res.Ticks, len(b))
		}
	})
}
