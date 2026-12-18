package vt

import "unicode/utf8"

// Key is a non-text key.
type Key uint8

// The keys EncodeKey knows. F1..F12 are KeyF1+n.
const (
	KeyNone Key = iota
	KeyUp
	KeyDown
	KeyRight
	KeyLeft
	KeyHome
	KeyEnd
	KeyPageUp
	KeyPageDown
	KeyInsert
	KeyDelete
	KeyEnter
	KeyTab
	KeyBackspace
	KeyEscape
	KeyF1
	KeyF2
	KeyF3
	KeyF4
	KeyF5
	KeyF6
	KeyF7
	KeyF8
	KeyF9
	KeyF10
	KeyF11
	KeyF12
)

// Mod is a set of modifier keys.
type Mod uint8

// The modifiers, numbered as xterm's parameter minus one (Shift 1, Alt 2,
// Ctrl 4).
const (
	ModShift Mod = 1 << iota
	ModAlt
	ModCtrl
)

var tildeCode = [...]int{
	KeyPageUp: 5, KeyPageDown: 6, KeyInsert: 2, KeyDelete: 3,
	KeyF5: 15, KeyF6: 17, KeyF7: 18, KeyF8: 19,
	KeyF9: 20, KeyF10: 21, KeyF11: 23, KeyF12: 24,
}

// EncodeKey is the byte sequence a terminal sends for key k with modifiers m
// (xterm ctlseqs, "PC-Style Function Keys" and "Normal/Application cursor
// keys"; ghostty src/input/key_encode.zig is the cross-check). It reads the
// cursor-key mode (DECCKM) from the screen. nil means the key has no encoding.
func (t *Term) EncodeKey(k Key, m Mod) []byte {
	mod := 1 + int(m&(ModShift|ModAlt|ModCtrl))
	csi := func(_ int, final byte) []byte {
		s := "\x1b["
		if mod > 1 {
			s += "1;" + itoa(mod)
		}
		return []byte(s + string(final))
	}
	switch k {
	case KeyUp, KeyDown, KeyRight, KeyLeft, KeyHome, KeyEnd:
		final := [...]byte{KeyUp: 'A', KeyDown: 'B', KeyRight: 'C', KeyLeft: 'D', KeyHome: 'H', KeyEnd: 'F'}[k]
		if mod == 1 && t.Has(ModeAppCursor) {
			return []byte{0x1b, 'O', final}
		}
		return csi(0, final)
	case KeyF1, KeyF2, KeyF3, KeyF4:
		final := byte('P' + (k - KeyF1))
		if mod == 1 {
			return []byte{0x1b, 'O', final}
		}
		return csi(0, final)
	case KeyEnter:
		return alt(m, []byte{'\r'})
	case KeyTab:
		if m&ModShift != 0 {
			return alt(m, []byte("\x1b[Z"))
		}
		return alt(m, []byte{'\t'})
	case KeyBackspace:
		if m&ModCtrl != 0 {
			return alt(m, []byte{0x08})
		}
		return alt(m, []byte{0x7f})
	case KeyEscape:
		return alt(m, []byte{0x1b})
	}
	if int(k) < len(tildeCode) && tildeCode[k] != 0 {
		s := "\x1b[" + itoa(tildeCode[k])
		if mod > 1 {
			s += ";" + itoa(mod)
		}
		return []byte(s + "~")
	}
	return nil
}

// alt prefixes ESC when Alt is held (the "meta sends escape" convention).
func alt(m Mod, b []byte) []byte {
	if m&ModAlt != 0 {
		return append([]byte{0x1b}, b...)
	}
	return b
}

// EncodeText is the bytes for typed text r with modifiers m: Ctrl turns
// a-z, @ [ \ ] ^ _ and ? into their C0 control (DEL for ?), Alt prefixes ESC.
// A rune outside the Unicode range, or a surrogate, encodes to nil.
func EncodeText(r rune, m Mod) []byte {
	if !utf8.ValidRune(r) {
		return nil
	}
	if m&ModCtrl != 0 {
		switch {
		case r >= 'a' && r <= 'z':
			r = r - 'a' + 1
		case r >= 'A' && r <= 'Z':
			r = r - 'A' + 1
		case r >= '@' && r <= '_':
			r = r - '@'
		case r == ' ':
			r = 0
		case r == '?':
			r = 0x7f
		}
	}
	return alt(m, utf8.AppendRune(nil, r))
}

// EncodePaste is what to write to the pty for pasted text. With bracketed
// paste on (?2004) it wraps the text in ESC[200~ ... ESC[201~ after removing
// every ESC byte so the text cannot end the bracket itself (the 8-bit C1 form
// needs no filter: a byte 0x9b is only a UTF-8 continuation here);
// otherwise line feeds become carriage returns, as xterm does.
func (t *Term) EncodePaste(text []byte) []byte {
	if !t.Has(ModeBracketedPaste) {
		out := make([]byte, 0, len(text))
		for _, c := range text {
			if c == '\n' {
				c = '\r'
			}
			out = append(out, c)
		}
		return out
	}
	out := make([]byte, 0, len(text)+12)
	out = append(out, "\x1b[200~"...)
	for _, c := range text {
		if c != 0x1b {
			out = append(out, c)
		}
	}
	return append(out, "\x1b[201~"...)
}
