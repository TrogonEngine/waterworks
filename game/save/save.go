// Package save writes and reads The Waterworks' save files (§13 M6.3,
// §14 save model, §15.6).
//
// # What a save holds
//
// A save is the session's action journal: the seed, the audio gains the
// session started with, and every recorded [session.Frame] from the first
// tick to the save, run-length encoded, with the tick and state hash at
// the save. The simulation is deterministic over that stream (the replay
// and playtest gates prove it every PR), so loading replays the journal
// into a fresh session and checks the hash: a save restores exactly, at
// any tick boundary, including in the middle of a room load (the load is
// re-requested by the same rule) and with scripts at any point. A build
// whose simulation differs refuses the save with [ErrDiverged] rather
// than resuming a different state.
//
// Load time grows with the time played (the playthrough replays at well
// over 50 times real time); a component snapshot is the follow-up for
// long sessions.
//
// # File layout (little-endian)
//
//	offset size
//	     0    8  magic "WWSAVE\r\n\x1a"
//	     8    4  format version (see [FormatVersion])
//	    12    4  flags: bit 0, streaming level
//	    16    8  seed
//	    24    8  tick at the save (frames journaled)
//	    32    8  state hash at the save
//	    40   20  audio gains at the first tick: master, music, sfx, voice, ui
//	    60    4  run count
//	    64    1  build label length, then the label (at most 64 bytes)
//	          1  start position name length, then the name (at most 32
//	             bytes; empty for the game's own start)
//	          …  runs: uvarint repeat count, then the frame without its tick
//	          4  CRC-32C of everything before it
//
// Every count and length is checked against [Limits] before anything is
// allocated (§15.15); NaN and infinite values are refused.
package save

import (
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"math"

	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
)

// FormatVersion is the save format this build writes. A file with a
// higher version is from a newer build: it is refused, never overwritten.
const FormatVersion = 1

const (
	headerSize = 65
	frameBytes = 4*4 + 1 + 1 + 4 // right, forward, yaw, pitch, flags, command, value
	flagStream = 1
	maxStart   = 32
)

// magic starts every save file.
const magic = "WWSAVE\r\n"

// checksum is the CRC-32C (Castagnoli) of b.
func checksum(b []byte) uint32 { return crc32.Checksum(b, crc32.MakeTable(crc32.Castagnoli)) }

// Errors.
var (
	// ErrFormat wraps every error about a malformed or damaged file.
	ErrFormat = errors.New("save: malformed file")
	// ErrNewer reports a save written by a newer build.
	ErrNewer = errors.New("save: written by a newer version of the game")
	// ErrDiverged reports a journal this build does not replay to the
	// recorded state: the simulation changed.
	ErrDiverged = errors.New("save: this build does not reproduce the saved state")
)

// Limits is the limits table for save files (§15.15: files players share
// are checked before allocating).
type Limits struct {
	MaxFileBytes int64  // the whole file
	MaxTicks     uint64 // frames journaled (about 310 hours at 60 Hz)
	MaxRuns      uint32 // run-length runs
	MaxLabel     int    // build label bytes
}

// DefaultLimits returns the table the game uses.
func DefaultLimits() Limits {
	return Limits{MaxFileBytes: 64 << 20, MaxTicks: 1 << 26, MaxRuns: 1 << 22, MaxLabel: 64}
}

// File is a decoded save.
type File struct {
	Version   uint32
	Streaming bool
	Seed      uint64
	Tick      uint64 // the session's input tick at the save
	Hash      uint64 // the session's state hash at the save
	Audio     [5]float32
	Label     string          // the build that wrote it, for messages
	Start     string          // the named start position, for test routes
	Frames    []session.Frame // ticks 1..Tick, in order
}

// Gains returns preferences carrying the file's starting audio gains,
// the only preferences the simulation reads.
func (f *File) Gains() settings.Preferences {
	p := settings.Defaults("en")
	p.Master, p.Music, p.SFX, p.Voice, p.UI = f.Audio[0], f.Audio[1], f.Audio[2], f.Audio[3], f.Audio[4]
	return p
}

// encodeFrame appends f without its tick.
func encodeFrame(dst []byte, f session.Frame) []byte {
	for _, v := range [4]float32{f.Right, f.Forward, f.Yaw, f.Pitch} {
		dst = binary.LittleEndian.AppendUint32(dst, math.Float32bits(v))
	}
	var flags byte
	if f.Run {
		flags |= 1
	}
	if f.Interact {
		flags |= 2
	}
	if f.Hold {
		flags |= 4
	}
	dst = append(dst, flags, byte(f.Command))
	return binary.LittleEndian.AppendUint32(dst, math.Float32bits(f.Value))
}

// Encode writes f. Frames must run from tick 1 without a gap.
func Encode(f *File) ([]byte, error) {
	lim := DefaultLimits()
	if f.Tick > lim.MaxTicks {
		return nil, fmt.Errorf("save: too many ticks: %d", f.Tick)
	}
	if uint64(len(f.Frames)) != f.Tick {
		return nil, fmt.Errorf("save: %d frames for tick %d", len(f.Frames), f.Tick)
	}
	if len(f.Label) > lim.MaxLabel || len(f.Start) > maxStart {
		return nil, fmt.Errorf("save: build label or start name too long")
	}
	for i, gain := range f.Audio {
		if !(gain >= 0 && gain <= 1) {
			return nil, fmt.Errorf("save: audio gain %d out of range", i)
		}
	}
	var body []byte
	runs := uint32(0)
	var body0 [frameBytes]byte
	for i := 0; i < len(f.Frames); {
		fr := f.Frames[i]
		if fr.Tick != uint64(i+1) {
			return nil, fmt.Errorf("save: frame %d has tick %d", i, fr.Tick)
		}
		if !fr.Valid() {
			return nil, fmt.Errorf("save: invalid action at tick %d", fr.Tick)
		}
		j := i + 1
		for j < len(f.Frames) && sameAction(f.Frames[j], fr) {
			if f.Frames[j].Tick != uint64(j+1) {
				return nil, fmt.Errorf("save: frame %d has tick %d", j, f.Frames[j].Tick)
			}
			j++
		}
		body = binary.AppendUvarint(body, uint64(j-i))
		body = append(body, encodeFrame(body0[:0], fr)...)
		runs++
		if runs > lim.MaxRuns || int64(headerSize+len(f.Label)+1+len(f.Start)+len(body)+4) > lim.MaxFileBytes {
			return nil, fmt.Errorf("save: encoded input exceeds save limits at tick %d", fr.Tick)
		}
		i = j
	}
	out := make([]byte, 0, headerSize+len(f.Label)+1+len(f.Start)+len(body)+4)
	out = append(out, magic...)
	out = binary.LittleEndian.AppendUint32(out, FormatVersion)
	var flags uint32
	if f.Streaming {
		flags |= flagStream
	}
	out = binary.LittleEndian.AppendUint32(out, flags)
	out = binary.LittleEndian.AppendUint64(out, f.Seed)
	out = binary.LittleEndian.AppendUint64(out, f.Tick)
	out = binary.LittleEndian.AppendUint64(out, f.Hash)
	for _, g := range f.Audio {
		out = binary.LittleEndian.AppendUint32(out, math.Float32bits(g))
	}
	out = binary.LittleEndian.AppendUint32(out, runs)
	out = append(out, byte(len(f.Label)))
	out = append(out, f.Label...)
	out = append(out, byte(len(f.Start)))
	out = append(out, f.Start...)
	out = append(out, body...)
	return binary.LittleEndian.AppendUint32(out, checksum(out)), nil
}

// sameAction reports whether two frames differ only in their ticks.
func sameAction(a, b session.Frame) bool {
	a.Tick, b.Tick = 0, 0
	return a == b
}

// PeekVersion returns the format version of a save without checking the
// rest, so a newer file can be told apart from a damaged one.
func PeekVersion(b []byte) (uint32, bool) {
	if len(b) < 12 || string(b[:8]) != magic {
		return 0, false
	}
	return binary.LittleEndian.Uint32(b[8:]), true
}

// Decode reads a save checked against lim. A newer format is [ErrNewer];
// anything else wrong is [ErrFormat].
func Decode(b []byte, lim Limits) (*File, error) {
	bad := func(format string, args ...any) error {
		return fmt.Errorf("%w: %s", ErrFormat, fmt.Sprintf(format, args...))
	}
	if int64(len(b)) > lim.MaxFileBytes {
		return nil, bad("%d bytes is over the %d-byte limit", len(b), lim.MaxFileBytes)
	}
	v, ok := PeekVersion(b)
	if !ok {
		return nil, bad("not a save")
	}
	if v > FormatVersion {
		return nil, fmt.Errorf("%w (format %d, this build reads %d)", ErrNewer, v, FormatVersion)
	}
	if v != FormatVersion {
		return nil, bad("format version %d", v)
	}
	if len(b) < headerSize+4 {
		return nil, bad("truncated header")
	}
	body, sum := b[:len(b)-4], binary.LittleEndian.Uint32(b[len(b)-4:])
	if checksum(body) != sum {
		return nil, bad("checksum mismatch")
	}
	f := &File{Version: v}
	flags := binary.LittleEndian.Uint32(b[12:])
	if flags&^flagStream != 0 {
		return nil, bad("unknown flags %#x", flags)
	}
	f.Streaming = flags&flagStream != 0
	f.Seed = binary.LittleEndian.Uint64(b[16:])
	f.Tick = binary.LittleEndian.Uint64(b[24:])
	f.Hash = binary.LittleEndian.Uint64(b[32:])
	for i := range f.Audio {
		f.Audio[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[40+4*i:]))
		if !(f.Audio[i] >= 0 && f.Audio[i] <= 1) {
			return nil, bad("audio gain %d out of range", i)
		}
	}
	runs := binary.LittleEndian.Uint32(b[60:])
	n := int(b[64])
	if f.Tick > lim.MaxTicks {
		return nil, bad("%d ticks is over the limit of %d", f.Tick, lim.MaxTicks)
	}
	if runs > lim.MaxRuns || uint64(runs) > f.Tick || (f.Tick > 0 && runs == 0) {
		return nil, bad("%d runs for %d ticks", runs, f.Tick)
	}
	if n > lim.MaxLabel || headerSize+n > len(body) {
		return nil, bad("build label of %d bytes", n)
	}
	f.Label = string(body[headerSize : headerSize+n])
	rest := body[headerSize+n:]
	if len(rest) < 1 || int(rest[0]) > maxStart || 1+int(rest[0]) > len(rest) {
		return nil, bad("bad start name")
	}
	f.Start, rest = string(rest[1:1+int(rest[0])]), rest[1+int(rest[0]):]
	// Each run takes at least 1 + frameBytes bytes: check before allocating.
	if uint64(len(rest)) < uint64(runs)*(1+frameBytes) {
		return nil, bad("%d runs in %d bytes", runs, len(rest))
	}
	f.Frames = make([]session.Frame, 0, f.Tick)
	for range runs {
		count, k := binary.Uvarint(rest)
		if k <= 0 || count == 0 || count > f.Tick-uint64(len(f.Frames)) || len(rest[k:]) < frameBytes {
			return nil, bad("bad run at tick %d", len(f.Frames)+1)
		}
		r := rest[k:]
		var fr session.Frame
		vals := [4]*float32{&fr.Right, &fr.Forward, &fr.Yaw, &fr.Pitch}
		for i := range 4 {
			*vals[i] = math.Float32frombits(binary.LittleEndian.Uint32(r[4*i:]))
		}
		fr.Value = math.Float32frombits(binary.LittleEndian.Uint32(r[18:]))
		fr.Command = session.Command(r[17])
		flags := r[16]
		if flags&^7 != 0 || !fr.Valid() {
			return nil, bad("bad frame at tick %d", len(f.Frames)+1)
		}
		fr.Run, fr.Interact, fr.Hold = flags&1 != 0, flags&2 != 0, flags&4 != 0
		for range count {
			fr.Tick = uint64(len(f.Frames)) + 1
			f.Frames = append(f.Frames, fr)
		}
		rest = r[frameBytes:]
	}
	if uint64(len(f.Frames)) != f.Tick || len(rest) != 0 {
		return nil, bad("%d frames and %d trailing bytes for tick %d", len(f.Frames), len(rest), f.Tick)
	}
	return f, nil
}
