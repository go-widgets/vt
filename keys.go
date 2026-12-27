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

// unsafePaste marks the bytes xterm replaces by a space in any text insertion,
// bracketed or not: NUL, BS, ENQ, EOT, ESC, DEL and the pty's special
// characters (button.c removeControls, disallowedPasteControls "STTY"). xterm
// reads those from the pty; this package has none, so the set holds the default
// ones of macOS, the BSDs and Linux: ^C ^\ ^U ^Z ^Q ^S ^W ^V ^R ^O, as in
// ghostty's src/input/paste.zig:54-77 (MIT, ghostty@18a63623), and two that
// ghostty leaves out: ^T (VSTATUS, which signals SIGINFO on macOS, FreeBSD and
// NetBSD) and ^Y (VDSUSP, which suspends the reader on macOS, OpenBSD and
// NetBSD).
var unsafePaste = func() (s [256]bool) {
	for _, c := range []byte{0x00, 0x08, 0x05, 0x04, 0x1b, 0x7f,
		0x03, 0x1c, 0x15, 0x1a, 0x11, 0x13, 0x17, 0x16, 0x12, 0x0f, 0x14, 0x19} {
		s[c] = true
	}
	return
}()

// EncodePaste is what to write to the pty for pasted text. Every byte of
// unsafePaste becomes a space, in both modes, so pasted text can neither end
// the bracket nor inject a signal or an escape sequence (ghostty
// paste.zig:83-99). With bracketed paste on (?2004) the text is then wrapped in
// ESC[200~ ... ESC[201~ (paste.zig:101-107); otherwise line feeds become
// carriage returns, as xterm does (paste.zig:109-116).
//
// The signal characters are the systems' defaults: one moved elsewhere with
// stty(1) or tcsetattr(3) is not known here and passes.
//
// A lone byte 0x9b (8-bit C1 CSI) is not filtered, as in ghostty: the text is
// UTF-8, where 0x9b is a continuation byte, and a terminal in UTF-8 mode, this
// package included, does not read it as C1.
func (t *Term) EncodePaste(text []byte) []byte {
	bracketed := t.Has(ModeBracketedPaste)
	out := make([]byte, 0, len(text)+12)
	if bracketed {
		out = append(out, "\x1b[200~"...)
	}
	for _, c := range text {
		switch {
		case unsafePaste[c]:
			c = ' '
		case c == '\n' && !bracketed:
			c = '\r'
		}
		out = append(out, c)
	}
	if bracketed {
		out = append(out, "\x1b[201~"...)
	}
	return out
}
