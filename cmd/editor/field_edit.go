package main

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/trogonengine/trogon/contracts/platform"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/plugins/text/shape"
)

type fieldClipboard interface {
	ClipboardRead() (string, error)
	ClipboardWrite(string) error
}

// Byte offsets always point to grapheme cluster boundaries: arrows and
// deletion step over a base letter and its marks together. Movement changes
// only the current snapshot, so undo restores the selection before a
// replacement.
type fieldEdit struct {
	text          string
	caret, anchor int
}

func (v fieldEdit) span() (int, int) {
	return min(v.caret, v.anchor), max(v.caret, v.anchor)
}

func (p *schemaPanel) replace(s string) {
	a, b := p.history[p.cursor].span()
	p.replaceSpan(a, b, s)
}

func (p *schemaPanel) replaceSpan(a, b int, s string) {
	v := p.history[p.cursor]
	if len(s) > core.MaxTextLen-(len(v.text)-(b-a)) {
		p.message = "Field too long"
		return
	}
	if !utf8.ValidString(s) || strings.IndexFunc(s, unicode.IsControl) >= 0 || strings.ContainsAny(s, "\u2028\u2029") {
		p.message = "Expected one line of UTF-8 text"
		return
	}
	p.message = ""
	pos := a + len(s)
	next := fieldEdit{v.text[:a] + s + v.text[b:], pos, pos}
	if next.text == v.text {
		p.history[p.cursor] = next
		return
	}
	p.history = append(p.history[:p.cursor+1], next)
	if len(p.history) > 512 {
		p.history = p.history[1:]
	}
	p.cursor = len(p.history) - 1
}

func (p *schemaPanel) editKey(k chord) {
	v := &p.history[p.cursor]
	a, b := v.span()
	if k.ctrl {
		switch k.key {
		case platform.KeyA:
			v.anchor, v.caret = 0, len(v.text)
		case platform.KeyZ:
			if !k.shift {
				p.cursor = max(0, p.cursor-1)
				return
			}
			fallthrough
		case platform.KeyY:
			p.cursor = min(len(p.history)-1, p.cursor+1)
		case platform.KeyC, platform.KeyX:
			if a == b {
				return
			}
			if p.clip == nil || p.clip.ClipboardWrite(v.text[a:b]) != nil {
				p.message = "Cannot copy selection"
			} else if k.key == platform.KeyX {
				p.replace("")
			}
		case platform.KeyV:
			if p.clip == nil {
				p.message = "Clipboard unavailable"
				return
			}
			s, err := p.clip.ClipboardRead()
			if err != nil {
				p.message = "Cannot read clipboard"
			} else if s != "" {
				p.replace(s)
			}
		}
		return
	}
	// In a right-to-left field the reading order runs leftward, so Left
	// steps forward through the text.
	forward := k.key == platform.KeyRight
	if k.key == platform.KeyLeft || k.key == platform.KeyRight {
		forward = forward != shape.BaseRTL(v.text)
	}
	switch k.key {
	case platform.KeyHome:
		v.caret = 0
	case platform.KeyEnd:
		v.caret = len(v.text)
	case platform.KeyLeft, platform.KeyRight:
		switch {
		case !k.shift && a != b && forward:
			v.caret = b
		case !k.shift && a != b:
			v.caret = a
		case forward:
			v.caret = shape.Next(v.text, v.caret)
		default:
			v.caret = shape.Prev(v.text, v.caret)
		}
	case platform.KeyBackspace, platform.KeyDelete:
		if a == b {
			if k.key == platform.KeyBackspace {
				a = shape.Prev(v.text, a)
			} else {
				b = shape.Next(v.text, b)
			}
		}
		p.replaceSpan(a, b, "")
		return
	default:
		return
	}
	if !k.shift {
		v.anchor = v.caret
	}
}
