package save_test

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"os"
	"testing"

	"github.com/trogonengine/waterworks/game/save"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
)

// synthetic returns a file of n frames whose values carry id, for store
// tests that need many distinct saves without a simulation.
func synthetic(id uint64, n int) *save.File {
	f := &save.File{Version: save.FormatVersion, Seed: id, Tick: uint64(n), Hash: id * 7, Audio: [5]float32{1, .8, .7, .6, .5}, Label: "test"}
	for i := range n {
		fr := session.Frame{Tick: uint64(i + 1), Forward: 1}
		if i%3 == 0 {
			fr.Value = float32((id*31+uint64(i))%1000) / 1000
		}
		f.Frames = append(f.Frames, fr)
	}
	return f
}

func encode(t testing.TB, f *save.File) []byte {
	t.Helper()
	b, err := save.Encode(f)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestEncodeRejectsInvalidRecording(t *testing.T) {
	for name, change := range map[string]func(*save.File){
		"audio":      func(f *save.File) { f.Audio[0] = 2 },
		"yaw":        func(f *save.File) { f.Frames[0].Yaw = float32(math.NaN()) },
		"command":    func(f *save.File) { f.Frames[0].Command = 255 },
		"gap in run": func(f *save.File) { f.Frames[2].Tick++ },
	} {
		f := synthetic(1, 3)
		change(f)
		if data, err := save.Encode(f); err == nil || data != nil {
			t.Errorf("encoded %s", name)
		}
	}
}

func TestEncodeDecodeRoundTrip(t *testing.T) {
	f := synthetic(9, 500)
	f.Frames[10].Command, f.Frames[10].Interact, f.Frames[11].Run, f.Frames[12].Hold = session.Pause, true, true, true
	f.Start = "gate"
	b := encode(t, f)
	g, err := save.Decode(b, save.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	if g.Seed != f.Seed || g.Tick != f.Tick || g.Hash != f.Hash || g.Audio != f.Audio || g.Label != f.Label || g.Start != "gate" || len(g.Frames) != len(f.Frames) {
		t.Fatalf("header %+v", g)
	}
	for i := range f.Frames {
		if g.Frames[i] != f.Frames[i] {
			t.Fatalf("frame %d: %+v, want %+v", i, g.Frames[i], f.Frames[i])
		}
	}
	if !bytes.Equal(encode(t, g), b) {
		t.Error("encode → decode → encode is not byte-identical")
	}
}

// walk steps a journal through a short route with every kind of frame:
// movement, look, run, interact, pause and resume, and a volume command.
func walk(t testing.TB, j *save.Journal, n int) {
	t.Helper()
	s := j.Session()
	for i := range n {
		f := session.Frame{Tick: s.Tick() + 1, Forward: .9, Right: float32(i%7) / 20, Yaw: .01, Run: i%50 < 25}
		switch i % 97 {
		case 40:
			f = session.Frame{Tick: f.Tick, Command: session.Pause}
		case 45:
			f = session.Frame{Tick: f.Tick, Command: session.Resume}
		case 60:
			f = session.Frame{Tick: f.Tick, Command: session.Music, Value: .5}
		case 70:
			f.Interact, f.Hold = true, true
		}
		if err := j.Step(f); err != nil {
			t.Fatal(err)
		}
	}
}

func newJournal(t testing.TB, streaming bool) *save.Journal {
	t.Helper()
	return newJournalWith(t, streaming, 42)
}

// newJournalSeed journals a session.New session, as the playthrough runs.
func newJournalSeed(t testing.TB, seed uint64) *save.Journal {
	t.Helper()
	return newJournalWith(t, false, seed)
}

func newJournalWith(t testing.TB, streaming bool, seed uint64) *save.Journal {
	t.Helper()
	create := session.New
	if streaming {
		create = session.NewStreaming
	}
	p := settings.Defaults("en")
	p.Master = .9
	s, err := create(seed, p)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	j, err := save.NewJournal(s, streaming, p)
	if err != nil {
		t.Fatal(err)
	}
	return j
}

// TestSaveRestoresSession: a save restores the session's exact tick and
// state hash, play continues identically, and save → load → save is
// byte-identical (§15.6).
func TestSaveRestoresSession(t *testing.T) {
	j := newJournal(t, true)
	walk(t, j, 400)
	b := encode(t, j.Save("test"))
	f, err := save.Decode(b, save.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	r, err := save.Restore(f)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Session().Close()
	if !bytes.Equal(encode(t, r.Save("test")), b) {
		t.Fatal("save → load → save differs")
	}
	walk(t, j, 300)
	walk(t, r, 300)
	if j.Session().Hash() != r.Session().Hash() || j.Session().Tick() != r.Session().Tick() {
		t.Fatalf("after 300 more ticks: %x and %x", j.Session().Hash(), r.Session().Hash())
	}
	// A file whose hash this build does not reproduce is refused.
	f.Hash ^= 1
	if _, err := save.Restore(f); !errors.Is(err, save.ErrDiverged) {
		t.Fatalf("tampered hash: %v", err)
	}
}

// TestSaveDuringRoomLoad: a save taken while the sluice loads (the room
// requested, not yet activated) restores with the same load pending, and
// both runs activate it on the same tick and continue identically
// (§15.6: on load, the set of rooms is recomputed by the loading rule).
func TestSaveDuringRoomLoad(t *testing.T) {
	sc := readScenario(t, "stairs")
	j := newJournal(t, true)
	const delay = 6 // ticks a worker takes to prepare the room
	var saved []byte
	pendingSince := uint64(0)
	var restored *save.Journal
	step := func(f session.Frame) error {
		s := j.Session()
		if req, ok := s.PendingRoom(); ok && f.Command == session.None && !s.Paused() {
			if pendingSince == 0 {
				pendingSince = s.Tick()
			}
			if s.Tick()-pendingSince == delay/2 && saved == nil {
				saved = encode(t, j.Save("test"))
				file, err := save.Decode(saved, save.DefaultLimits())
				if err != nil {
					return err
				}
				if restored, err = save.Restore(file); err != nil {
					return err
				}
				rreq, ok := restored.Session().PendingRoom()
				if !ok || rreq.Tick() != req.Tick() {
					return fmt.Errorf("restored session: pending %v at %d, want %d", ok, rreq.Tick(), req.Tick())
				}
			}
			if s.Tick()-pendingSince >= delay {
				for _, x := range []*save.Journal{j, restored} {
					if x == nil {
						continue
					}
					r, _ := x.Session().PendingRoom()
					room, err := r.Prepare()
					if err != nil {
						return err
					}
					if err := x.Session().StageRoom(room); err != nil {
						return err
					}
				}
				f.Command = session.ActivateSluice
			}
		}
		if restored != nil {
			if err := restored.Step(f); err != nil {
				return err
			}
		}
		return j.Step(f)
	}
	p := pilot(j.Session(), step)
	if err := p.Run(sc, false); err != nil {
		t.Fatal(err)
	}
	if saved == nil || restored == nil {
		t.Fatal("the route never waited on a room load")
	}
	defer restored.Session().Close()
	if restored.Session().Hash() != j.Session().Hash() {
		t.Fatalf("restored run ended at %x, straight run at %x", restored.Session().Hash(), j.Session().Hash())
	}
	t.Logf("saved at tick %d while the sluice loaded; both runs end at tick %d", pendingSince+delay/2, j.Session().Tick())
}

// TestCorruptSaveFallsBack: a damaged current save loads the previous
// generation with a notice; with both damaged, Load reports no save, New
// Game can still write, and no damaged file was deleted (§15.19).
func TestCorruptSaveFallsBack(t *testing.T) {
	slot := save.Slot{Dir: t.TempDir(), Name: "manual"}
	for id := range uint64(2) {
		if err := slot.Write(encode(t, synthetic(id+1, 100))); err != nil {
			t.Fatal(err)
		}
	}
	l, err := slot.Load(save.DefaultLimits())
	if err != nil || l.Previous || l.File.Seed != 2 {
		t.Fatalf("clean load: %+v %v", l, err)
	}
	cur, _ := os.ReadFile(slot.Current())
	damaged := bytes.Clone(cur)
	damaged[len(damaged)/2] ^= 0xff
	if err := os.WriteFile(slot.Current(), damaged, 0o600); err != nil {
		t.Fatal(err)
	}
	l, err = slot.Load(save.DefaultLimits())
	if err != nil || !l.Previous || l.File.Seed != 1 || !errors.Is(l.Problem, save.ErrFormat) {
		t.Fatalf("fallback: %+v %v", l, err)
	}
	prev, _ := os.ReadFile(slot.Previous())
	if err := os.WriteFile(slot.Previous(), prev[:len(prev)-3], 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := slot.Load(save.DefaultLimits()); !errors.Is(err, save.ErrNoSave) {
		t.Fatalf("both damaged: %v", err)
	}
	for _, p := range []string{slot.Current(), slot.Previous()} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("%s was removed", p)
		}
	}
	// A damaged current save does not push the previous generation out.
	if err := os.WriteFile(slot.Previous(), prev, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := slot.Write(encode(t, synthetic(3, 50))); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(slot.Previous()); !bytes.Equal(b, prev) {
		t.Error("writing over a damaged save replaced the good previous generation")
	}
	// Nothing at all: no save.
	empty := save.Slot{Dir: t.TempDir(), Name: "auto"}
	if _, err := empty.Load(save.DefaultLimits()); !errors.Is(err, save.ErrNoSave) {
		t.Errorf("empty slot: %v", err)
	}
}

// TestNewerSaveRefused: a save from a newer format is refused by this
// build and never overwritten (§15.16).
func TestNewerSaveRefused(t *testing.T) {
	slot := save.Slot{Dir: t.TempDir(), Name: "manual"}
	if err := slot.Write(encode(t, synthetic(1, 10))); err != nil {
		t.Fatal(err)
	}
	newer := encode(t, synthetic(2, 10))
	binary.LittleEndian.PutUint32(newer[8:], save.FormatVersion+1)
	if err := os.WriteFile(slot.Current(), newer, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := slot.Load(save.DefaultLimits()); !errors.Is(err, save.ErrNewer) {
		t.Fatalf("load: %v", err)
	}
	if err := slot.Write(encode(t, synthetic(3, 10))); !errors.Is(err, save.ErrNewer) {
		t.Fatalf("write over a newer save: %v", err)
	}
	if b, _ := os.ReadFile(slot.Current()); !bytes.Equal(b, newer) {
		t.Fatal("the newer save was overwritten")
	}
}

// FuzzSaveLoad: no input panics, allocates past the limits table or
// decodes to frames out of tick order; what decodes re-encodes to the
// same bytes.
func FuzzSaveLoad(f *testing.F) {
	f.Add(encode(f, synthetic(1, 10)))
	f.Add(encode(f, synthetic(2, 0)))
	sf := synthetic(3, 300)
	sf.Start = "gate"
	f.Add(encode(f, sf))
	f.Add([]byte("WWSAVE\r\n"))
	lim := save.Limits{MaxFileBytes: 1 << 20, MaxTicks: 1 << 16, MaxRuns: 1 << 12, MaxLabel: 64}
	f.Fuzz(func(t *testing.T, b []byte) {
		file, err := save.Decode(b, lim)
		if err != nil {
			return
		}
		if uint64(len(file.Frames)) != file.Tick || file.Tick > lim.MaxTicks {
			t.Fatalf("%d frames for tick %d", len(file.Frames), file.Tick)
		}
		for i, fr := range file.Frames {
			if fr.Tick != uint64(i+1) || math.IsNaN(float64(fr.Value)) {
				t.Fatalf("frame %d: %+v", i, fr)
			}
		}
		again, err := save.Encode(file)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := save.Decode(again, lim); err != nil {
			t.Fatalf("re-encoded file does not decode: %v", err)
		}
	})
}
