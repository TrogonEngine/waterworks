package dbus

import (
	"encoding/binary"
	"errors"
)

// Message types.
const (
	TypeCall   byte = 1
	TypeReturn byte = 2
	TypeError  byte = 3
	TypeSignal byte = 4
)

// Limits checked before a message's buffers are allocated. The protocol
// allows 128 MiB; nothing the game reads comes near these.
const (
	maxBody   = 1 << 20
	maxFields = 1 << 16
)

// Header field codes.
const (
	fieldPath      byte = 1
	fieldInterface byte = 2
	fieldMember    byte = 3
	fieldReplyTo   byte = 5
	fieldDest      byte = 6
	fieldSender    byte = 7
	fieldSignature byte = 8
)

var errHeader = errors.New("dbus: bad header")

// Message is one D-Bus message. Body holds the arguments, described by Sig;
// read it with a [Decoder].
type Message struct {
	Type                                  byte
	Serial, ReplyTo                       uint32
	Path, Interface, Member, Dest, Sender string
	Sig                                   string
	Body                                  []byte
	FDs                                   []int // owned by the receiver
}

// Encoder builds little-endian D-Bus data with its alignment.
type Encoder struct{ B []byte }

// Pad aligns the next value to n bytes.
func (e *Encoder) Pad(n int) {
	for len(e.B)%n != 0 {
		e.B = append(e.B, 0)
	}
}

// Uint32 appends a UINT32.
func (e *Encoder) Uint32(v uint32) { e.Pad(4); e.B = binary.LittleEndian.AppendUint32(e.B, v) }

// Bool appends a BOOLEAN.
func (e *Encoder) Bool(v bool) {
	if v {
		e.Uint32(1)
	} else {
		e.Uint32(0)
	}
}

// String appends a STRING or an OBJECT_PATH.
func (e *Encoder) String(s string) {
	e.Uint32(uint32(len(s)))
	e.B = append(append(e.B, s...), 0)
}

// Signature appends a SIGNATURE.
func (e *Encoder) Signature(s string) {
	e.B = append(append(append(e.B, byte(len(s))), s...), 0)
}

func (e *Encoder) field(code byte, typ, v string) {
	if v == "" {
		return
	}
	e.Pad(8)
	e.B = append(e.B, code)
	e.Signature(typ)
	if typ == "g" {
		e.Signature(v)
	} else {
		e.String(v)
	}
}

// Marshal returns the message's bytes. File descriptors are not part of
// them.
func (m Message) Marshal() []byte {
	var h Encoder
	h.B = []byte{'l', m.Type, 0, 1}
	h.Uint32(uint32(len(m.Body)))
	h.Uint32(m.Serial)
	h.Uint32(0) // header field array length, patched below
	start := len(h.B)
	h.field(fieldPath, "o", m.Path)
	h.field(fieldInterface, "s", m.Interface)
	h.field(fieldMember, "s", m.Member)
	if m.ReplyTo != 0 {
		h.Pad(8)
		h.B = append(h.B, fieldReplyTo)
		h.Signature("u")
		h.Uint32(m.ReplyTo)
	}
	h.field(fieldDest, "s", m.Dest)
	h.field(fieldSender, "s", m.Sender)
	h.field(fieldSignature, "g", m.Sig)
	binary.LittleEndian.PutUint32(h.B[12:], uint32(len(h.B)-start))
	h.Pad(8)
	return append(h.B, m.Body...)
}

// parseFields reads the header field array into m.
func (m *Message) parseFields(b []byte) error {
	d := Decoder{B: b}
	for d.Pad(8); d.pos < len(b); d.Pad(8) {
		code := d.Byte()
		typ := d.Signature()
		var s string
		var u uint32
		switch typ {
		case "u":
			u = d.Uint32()
		case "g":
			s = d.Signature()
		case "s", "o":
			s = d.String()
		default:
			return errHeader
		}
		if d.Failed() {
			return errHeader
		}
		switch code {
		case fieldPath:
			m.Path = s
		case fieldInterface:
			m.Interface = s
		case fieldMember:
			m.Member = s
		case fieldReplyTo:
			m.ReplyTo = u
		case fieldDest:
			m.Dest = s
		case fieldSender:
			m.Sender = s
		case fieldSignature:
			m.Sig = s
		}
	}
	return nil
}

// Decoder reads little-endian D-Bus data with its alignment. A read past
// the end returns a zero value and sets [Decoder.Failed].
type Decoder struct {
	B    []byte
	pos  int
	fail bool
}

// Failed reports whether any read ran past the end.
func (d *Decoder) Failed() bool { return d.fail }

// Pos returns the offset of the next read.
func (d *Decoder) Pos() int { return d.pos }

// Pad skips to a multiple of n bytes.
func (d *Decoder) Pad(n int) { d.pos = (d.pos + n - 1) / n * n }

func (d *Decoder) take(n int) []byte {
	if d.fail || n < 0 || d.pos > len(d.B) || n > len(d.B)-d.pos {
		d.fail = true
		return nil
	}
	b := d.B[d.pos : d.pos+n]
	d.pos += n
	return b
}

// Byte reads a BYTE.
func (d *Decoder) Byte() byte {
	if b := d.take(1); b != nil {
		return b[0]
	}
	return 0
}

// Uint32 reads a UINT32.
func (d *Decoder) Uint32() uint32 {
	d.Pad(4)
	if b := d.take(4); b != nil {
		return binary.LittleEndian.Uint32(b)
	}
	return 0
}

// Bool reads a BOOLEAN.
func (d *Decoder) Bool() bool { return d.Uint32() == 1 }

// String reads a STRING or an OBJECT_PATH.
func (d *Decoder) String() string {
	n := d.Uint32()
	if uint64(n) > uint64(len(d.B)) {
		d.fail = true
		return ""
	}
	return d.text(int(n))
}

// Signature reads a SIGNATURE.
func (d *Decoder) Signature() string { return d.text(int(d.Byte())) }

func (d *Decoder) text(n int) string {
	b := d.take(n + 1)
	if b == nil {
		return ""
	}
	return string(b[:n])
}
