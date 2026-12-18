package vt

import (
	"bytes"
	"testing"
)

func TestModeBits(t *testing.T) {
	want := map[int]Mode{
		1: ModeAppCursor, 66: ModeKeypad, 1000: ModeMouseX10, 1002: ModeMouseDrag,
		1003: ModeMouseAny, 1004: ModeFocus, 1006: ModeMouseSGR,
		2004: ModeBracketedPaste, 2026: ModeSync, 0: 0, 7: 0, 1001: 0,
	}
	for n, m := range want {
		if got := modeBit(n); got != m {
			t.Errorf("modeBit(%d) = %b, want %b", n, got, m)
		}
	}
}

func TestReportModeStates(t *testing.T) {
	var got bytes.Buffer
	tm := New(20, 10)
	tm.SetReply(func(b []byte) { got.Write(b) })
	cases := []struct{ in, want string }{
		{"\x1b[?6$p", "\x1b[?6;2$y"},
		{"\x1b[?6h\x1b[?6$p", "\x1b[?6;1$y"},
		{"\x1b[?7$p", "\x1b[?7;1$y"},
		{"\x1b[?7l\x1b[?7$p", "\x1b[?7;2$y"},
		{"\x1b[?66$p", "\x1b[?66;2$y"},
		{"\x1b[?66h\x1b[?66$p", "\x1b[?66;1$y"},
		{"\x1b[?1003h\x1b[?1003$p", "\x1b[?1003;1$y"},
		{"\x1b[?1000$p", "\x1b[?1000;2$y"},
		{"\x1b[?9999$p", "\x1b[?9999;0$y"},
	}
	for _, c := range cases {
		got.Reset()
		tm.WriteString(c.in)
		if got.String() != c.want {
			t.Errorf("%q: got %q want %q", c.in, got.String(), c.want)
		}
	}
}
