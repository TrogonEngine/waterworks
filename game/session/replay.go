//go:build dev

package session

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"io"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/waterworks/game/settings"
)

// Game-specific data follows core.ReplayHeader. The record size is fixed.
// Tick zero is reserved for a mandatory footer, including for an empty run.
type profile struct {
	Magic                   [4]byte
	Start                   [16]byte
	Audio                   [5]float32
	Sensitivity             float32
	InvertY, PauseUnfocused bool
}
type record struct {
	Input Frame
	Hash  uint64
}

// maxReplayTicks is the replay entry of the limits table for shared files
// (§15.15): about 310 hours at 60 ticks a second.
const maxReplayTicks = 1 << 26

// Result is comparable across all hosts that use this simulation.
type Result struct {
	Ticks, Hash uint64
}

// Recorder owns a buffered stream, but not the caller's file.
type Recorder struct {
	s       *Session
	out     *bufio.Writer
	crc     uint32
	buf     [64]byte
	err     error
	closed  bool
	profile profile
	started bool
}

func (s *Session) Record(w io.Writer) (*Recorder, error) {
	if s.Tick() != 0 {
		return nil, fmt.Errorf("recording requires a fresh session")
	}
	header, err := s.HeaderBytes()
	if err != nil {
		return nil, err
	}
	r := &Recorder{s: s, out: bufio.NewWriter(w)}
	r.write(header)
	version := byte(1)
	if s.sluice != nil {
		version = 2
	}
	r.profile = profile{Magic: [4]byte{'W', 'W', 'R', version}, Audio: s.audio, Sensitivity: s.profile.Sensitivity, InvertY: s.profile.InvertY, PauseUnfocused: s.profile.PauseUnfocused}
	return r, r.err
}

func (s *Session) HeaderBytes() ([]byte, error) {
	h := s.Header()
	return h.MarshalBinary()
}

func (r *Recorder) write(data []byte) {
	if r.err != nil {
		return
	}
	r.crc = crc32.Update(r.crc, crc32.IEEETable, data)
	_, r.err = r.out.Write(data)
}

func (r *Recorder) encode(v any) {
	n, err := binary.Encode(r.buf[:], binary.LittleEndian, v)
	if err != nil {
		r.err = err
		return
	}
	r.write(r.buf[:n])
}

// A scenario can select its start after Record but before the first input.
func (r *Recorder) writeProfile() {
	if r.started {
		return
	}
	r.started = true
	if len(r.s.startName) > len(r.profile.Start) {
		r.err = fmt.Errorf("recording start name too long")
		return
	}
	copy(r.profile.Start[:], r.s.startName)
	r.encode(r.profile)
}

// Step advances the simulation and records the post-capture actions and
// the resulting world hash. A failed write poisons the recording.
func (r *Recorder) Step(f Frame) error {
	if r.closed {
		return io.ErrClosedPipe
	}
	r.writeProfile()
	if r.err != nil {
		return r.err
	}
	if err := r.s.Step(f); err != nil {
		r.err = err
		return err
	}
	r.encode(record{f, r.s.Hash()})
	return r.err
}

func (r *Recorder) Close() error {
	if !r.closed {
		r.closed = true
		r.writeProfile()
		r.encode(record{Hash: r.s.Hash()})
		if r.err == nil {
			r.err = binary.Write(r.out, binary.LittleEndian, r.crc)
		}
		if r.err == nil {
			r.err = r.out.Flush()
		}
	}
	return r.err
}

// Replay verifies the header before processing any input. A short last
// record, missing footer or trailing bytes make the stream invalid.
func Replay(src io.Reader) (Result, error) {
	br := bufio.NewReader(src)
	sum := crc32.NewIEEE()
	in := io.TeeReader(br, sum)
	h, err := core.ReadReplayHeader(in)
	if err != nil {
		return Result{}, err
	}
	var p profile
	if err = binary.Read(in, binary.LittleEndian, &p); err != nil || (p.Magic != [4]byte{'W', 'W', 'R', 1} && p.Magic != [4]byte{'W', 'W', 'R', 2}) || h.StartTick != 0 {
		return Result{}, fmt.Errorf("%w: expected Waterworks actions v1 or v2", core.ErrReplayFormat)
	}
	prefs := settings.Defaults("en")
	prefs.Master, prefs.Music, prefs.SFX, prefs.Voice, prefs.UI = p.Audio[0], p.Audio[1], p.Audio[2], p.Audio[3], p.Audio[4]
	for _, gain := range p.Audio {
		if !(gain >= 0 && gain <= 1) {
			return Result{}, core.ErrReplayFormat
		}
	}
	create := New
	if p.Magic[3] == 2 {
		create = NewStreaming
	}
	s, err := create(h.Seed, prefs)
	if err != nil {
		return Result{}, err
	}
	defer s.Close()
	if name := string(bytes.TrimRight(p.Start[:], "\x00")); name != "" {
		if err := s.PlaceKeeper(name); err != nil {
			return Result{}, fmt.Errorf("%w: %v", core.ErrReplayFormat, err)
		}
	}
	current := s.Header()
	if err = h.Verifiable(&current); err != nil {
		return Result{}, err
	}
	var buf [64]byte
	b := buf[:binary.Size(record{})]
	for {
		if s.Tick() >= maxReplayTicks {
			return Result{}, fmt.Errorf("%w: over %d ticks", core.ErrReplayFormat, maxReplayTicks)
		}
		if _, err = io.ReadFull(in, b); err != nil {
			return Result{}, fmt.Errorf("%w: action after tick %d: %w", core.ErrReplayFormat, s.Tick(), err)
		}
		var rec record
		if _, err = binary.Decode(b, binary.LittleEndian, &rec); err != nil {
			return Result{}, err
		}
		if rec.Input.Tick == 0 {
			var checksum uint32
			if rec.Input != (Frame{}) || rec.Hash != s.Hash() || binary.Read(br, binary.LittleEndian, &checksum) != nil || sum.Sum32() != checksum {
				return Result{}, fmt.Errorf("%w: invalid footer", core.ErrReplayFormat)
			}
			if _, err = br.ReadByte(); err != io.EOF {
				return Result{}, fmt.Errorf("%w: trailing data", core.ErrReplayFormat)
			}
			return Result{s.Tick(), s.Hash()}, nil
		}
		// The recording owns activation timing. Decode synchronously during
		// verification so host scheduling cannot move the gate to another tick.
		if rec.Input.Command == ActivateSluice {
			req, ok := s.PendingRoom()
			if !ok {
				return Result{}, core.ErrReplayFormat
			}
			room, err := req.Prepare()
			if err != nil {
				return Result{}, err
			}
			if err := s.StageRoom(room); err != nil {
				return Result{}, err
			}
		}
		if err = s.Step(rec.Input); err != nil {
			return Result{}, fmt.Errorf("%w: %w", core.ErrReplayFormat, err)
		}
		if got := s.Hash(); got != rec.Hash {
			return Result{}, fmt.Errorf("replay diverged at tick %d: got %016x, want %016x", s.Tick(), got, rec.Hash)
		}
	}
}
