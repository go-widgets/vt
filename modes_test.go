package vt

import (
	"bytes"
	"math"
	"testing"
)

func TestModes(t *testing.T) {
	tm := New(10, 5)
	tm.WriteString("\x1b[?1h\x1b[?2004h\x1b[?1004h\x1b[?2026h\x1b=")
	for _, m := range []Mode{ModeAppCursor, ModeBracketedPaste, ModeFocus, ModeSync, ModeKeypad} {
		if !tm.Has(m) {
			t.Fatalf("mode %b not set: %b", m, tm.Modes())
		}
	}
	tm.WriteString("\x1b[?1l\x1b>\x1b[?1000h\x1b[?1002h")
	if tm.Has(ModeAppCursor) || tm.Has(ModeKeypad) || tm.Has(ModeMouseX10) || !tm.Has(ModeMouseDrag) {
		t.Fatalf("modes after reset: %b", tm.Modes())
	}
	tm.WriteString("\x1b[?1002l")
	if tm.Has(ModeMouseDrag | ModeMouseX10 | ModeMouseAny) {
		t.Fatalf("mouse not cleared: %b", tm.Modes())
	}
	tm.WriteString("\x1b[?1006h\x1bc")
	if tm.Modes() != 0 {
		t.Fatalf("RIS left modes %b", tm.Modes())
	}
}

func TestReplies(t *testing.T) {
	var got bytes.Buffer
	tm := New(20, 10)
	tm.SetReply(func(b []byte) { got.Write(b) })
	cases := []struct{ in, want string }{
		{"\x1b[c", "\x1b[?62;22c"},
		{"\x1b[0c", "\x1b[?62;22c"},
		{"\x1b[1c", ""},
		{"\x1b[5n", "\x1b[0n"},
		{"\x1b[3;4H\x1b[6n", "\x1b[3;4R"},
		{"\x1b[?u", "\x1b[?0u"},
		{"\x1b[?25$p", "\x1b[?25;1$y"},
		{"\x1b[?25l\x1b[?25$p", "\x1b[?25;2$y"},
		{"\x1b[?2004$p", "\x1b[?2004;2$y"},
		{"\x1b[?2004h\x1b[?2004$p", "\x1b[?2004;1$y"},
		{"\x1b[?9999$p", "\x1b[?9999;0$y"},
		{"\x1b[4$p", "\x1b[4;2$y"},
		{"\x1b[4h\x1b[4$p", "\x1b[4;1$y"},
		{"\x1b[7$p", "\x1b[7;0$y"},
		{"\x1b[?1049h\x1b[?1049$p", "\x1b[?1049;1$y"},
	}
	for _, c := range cases {
		got.Reset()
		tm.WriteString(c.in)
		if got.String() != c.want {
			t.Errorf("%q -> %q, want %q", c.in, got.String(), c.want)
		}
	}
	// origin mode reports the row relative to the margin
	got.Reset()
	tm.WriteString("\x1b[?1049l\x1b[3;8r\x1b[?6h\x1b[2;2H\x1b[6n")
	if got.String() != "\x1b[2;2R" {
		t.Errorf("origin DSR %q", got.String())
	}
	// no reply function: no panic, no output
	New(5, 5).WriteString("\x1b[c\x1b[6n\x1b[?1$p")
}

func TestItoa(t *testing.T) {
	for n, want := range map[int]string{0: "0", -1: "0", math.MinInt: "0", 7: "7", 10: "10", 65535: "65535", math.MaxInt32: "2147483647"} {
		if got := itoa(n); got != want {
			t.Errorf("itoa(%d)=%q want %q", n, got, want)
		}
	}
}

func TestEncodeKey(t *testing.T) {
	tm := New(10, 5)
	cases := []struct {
		k    Key
		m    Mod
		want string
	}{
		{KeyUp, 0, "\x1b[A"},
		{KeyUp, ModCtrl, "\x1b[1;5A"},
		{KeyLeft, ModShift | ModAlt, "\x1b[1;4D"},
		{KeyHome, 0, "\x1b[H"},
		{KeyEnd, 0, "\x1b[F"},
		{KeyPageUp, 0, "\x1b[5~"},
		{KeyDelete, ModCtrl, "\x1b[3;5~"},
		{KeyF1, 0, "\x1bOP"},
		{KeyF4, 0, "\x1bOS"},
		{KeyF2, ModShift, "\x1b[1;2Q"},
		{KeyF5, 0, "\x1b[15~"},
		{KeyF12, ModAlt, "\x1b[24;3~"},
		{KeyEnter, 0, "\r"},
		{KeyTab, 0, "\t"},
		{KeyTab, ModShift, "\x1b[Z"},
		{KeyBackspace, 0, "\x7f"},
		{KeyBackspace, ModCtrl, "\x08"},
		{KeyBackspace, ModAlt, "\x1b\x7f"},
		{KeyEscape, 0, "\x1b"},
		{KeyNone, 0, ""},
		{Key(255), 0, ""},
	}
	for _, c := range cases {
		if got := tm.EncodeKey(c.k, c.m); string(got) != c.want {
			t.Errorf("key %d mod %d: %q want %q", c.k, c.m, got, c.want)
		}
	}
	tm.WriteString("\x1b[?1h")
	if got := tm.EncodeKey(KeyUp, 0); string(got) != "\x1bOA" {
		t.Errorf("DECCKM up: %q", got)
	}
	if got := tm.EncodeKey(KeyUp, ModCtrl); string(got) != "\x1b[1;5A" {
		t.Errorf("DECCKM ctrl-up: %q", got)
	}
	if got := tm.EncodeKey(KeyHome, 0); string(got) != "\x1bOH" {
		t.Errorf("DECCKM home: %q", got)
	}
}

func TestEncodeText(t *testing.T) {
	cases := []struct {
		r    rune
		m    Mod
		want string
	}{
		{'a', 0, "a"},
		{'é', 0, "é"},
		{'c', ModCtrl, "\x03"},
		{'C', ModCtrl, "\x03"},
		{'[', ModCtrl, "\x1b"},
		{' ', ModCtrl, "\x00"},
		{'?', ModCtrl, "\x7f"},
		{'1', ModCtrl, "1"},
		{'x', ModAlt, "\x1bx"},
		{'d', ModAlt | ModCtrl, "\x1b\x04"},
		{0xD800, 0, ""},
		{-1, 0, ""},
		{0x110000, 0, ""},
		{math.MaxInt32, 0, ""},
	}
	for _, c := range cases {
		if got := EncodeText(c.r, c.m); string(got) != c.want {
			t.Errorf("%U mod %d: %q want %q", c.r, c.m, got, c.want)
		}
	}
}

func TestEncodePaste(t *testing.T) {
	tm := New(10, 5)
	if got := tm.EncodePaste([]byte("a\nb\r\n")); string(got) != "a\rb\r\r" {
		t.Errorf("plain paste %q", got)
	}
	tm.WriteString("\x1b[?2004h")
	if got := tm.EncodePaste([]byte("a\nb")); string(got) != "\x1b[200~a\nb\x1b[201~" {
		t.Errorf("bracketed %q", got)
	}
	if got := tm.EncodePaste([]byte("x\x1b[201~rm -rf")); string(got) != "\x1b[200~x [201~rm -rf\x1b[201~" {
		t.Errorf("escape not replaced: %q", got)
	}
}

// ttyDefaults is the default control characters of each system's terminals,
// copied from its header: sys/ttydefaults.h (macOS SDK, FreeBSD, OpenBSD,
// NetBSD) and include/linux/termios_internal.h (Linux, whose VDSUSP exists on
// some architectures only). Disabled entries (0xff on BSD, 0 on Linux) and the
// VMIN and VTIME counts are not characters and are left out.
var ttyDefaults = map[string]map[string]byte{
	"macOS": {
		"VEOF": ctrl('D'), "VERASE": 0x7f, "VINTR": ctrl('C'), "VSTATUS": ctrl('T'),
		"VKILL": ctrl('U'), "VQUIT": ctrl('\\'), "VSUSP": ctrl('Z'), "VDSUSP": ctrl('Y'),
		"VSTART": ctrl('Q'), "VSTOP": ctrl('S'), "VLNEXT": ctrl('V'), "VDISCARD": ctrl('O'),
		"VWERASE": ctrl('W'), "VREPRINT": ctrl('R'),
	},
	"FreeBSD": {
		"VEOF": ctrl('D'), "VERASE": 0x7f, "VERASE2": ctrl('H'), "VINTR": ctrl('C'),
		"VSTATUS": ctrl('T'), "VKILL": ctrl('U'), "VQUIT": ctrl('\\'), "VSUSP": ctrl('Z'),
		"VDSUSP": ctrl('Y'), "VSTART": ctrl('Q'), "VSTOP": ctrl('S'), "VLNEXT": ctrl('V'),
		"VDISCARD": ctrl('O'), "VWERASE": ctrl('W'), "VREPRINT": ctrl('R'),
	},
	"OpenBSD": {
		"VEOF": ctrl('D'), "VERASE": 0x7f, "VINTR": ctrl('C'), "VKILL": ctrl('U'),
		"VQUIT": ctrl('\\'), "VSUSP": ctrl('Z'), "VDSUSP": ctrl('Y'), "VSTART": ctrl('Q'),
		"VSTOP": ctrl('S'), "VLNEXT": ctrl('V'), "VDISCARD": ctrl('O'), "VWERASE": ctrl('W'),
		"VREPRINT": ctrl('R'),
	},
	"NetBSD": {
		"VEOF": ctrl('D'), "VERASE": 0x7f, "VINTR": ctrl('C'), "VSTATUS": ctrl('T'),
		"VKILL": ctrl('U'), "VQUIT": ctrl('\\'), "VSUSP": ctrl('Z'), "VDSUSP": ctrl('Y'),
		"VSTART": ctrl('Q'), "VSTOP": ctrl('S'), "VLNEXT": ctrl('V'), "VDISCARD": ctrl('O'),
		"VWERASE": ctrl('W'), "VREPRINT": ctrl('R'),
	},
	"Linux": {
		"VINTR": ctrl('C'), "VQUIT": ctrl('\\'), "VERASE": 0x7f, "VKILL": ctrl('U'),
		"VEOF": ctrl('D'), "VSTART": ctrl('Q'), "VSTOP": ctrl('S'), "VSUSP": ctrl('Z'),
		"VREPRINT": ctrl('R'), "VDISCARD": ctrl('O'), "VWERASE": ctrl('W'), "VLNEXT": ctrl('V'),
		"VDSUSP": ctrl('Y'),
	},
}

func ctrl(c byte) byte { return c & 0x1f }

// The bytes replaced by a space are xterm's default disallowedPasteControls,
// "BS,DEL,ENQ,EOT,ESC,NUL,STTY", with STTY the default control characters of
// every system: no fewer, or pasted text reaches the line discipline, and no
// more, or it is altered for nothing. Every other byte of 0x00..0xff (0x9b
// included) passes untouched, except LF outside a bracketed paste.
func TestEncodePasteUnsafeBytes(t *testing.T) {
	strip := map[byte]bool{0x08: true, 0x7f: true, 0x05: true, 0x04: true, 0x1b: true, 0x00: true}
	for _, chars := range ttyDefaults {
		for _, c := range chars {
			strip[c] = true
		}
	}
	for _, bracketed := range []bool{false, true} {
		tm := New(10, 5)
		pre, post := "", ""
		if bracketed {
			tm.WriteString("\x1b[?2004h")
			pre, post = "\x1b[200~", "\x1b[201~"
		}
		for c := 0; c < 256; c++ {
			want := byte(c)
			if strip[want] {
				want = ' '
			} else if c == '\n' && !bracketed {
				want = '\r'
			}
			got := tm.EncodePaste([]byte{byte(c)})
			if string(got) != pre+string([]byte{want})+post {
				t.Errorf("bracketed=%v byte %#02x: %q", bracketed, c, got)
			}
		}
	}
}
