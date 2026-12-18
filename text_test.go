package vt

import (
	"runtime"
	"strings"
	"testing"
	"unicode/utf8"
)

func textOf(tm *Term, a, b Pos) string { return tm.Text(a, b) }

func TestTextBasic(t *testing.T) {
	tm := New(10, 4)
	tm.WriteString("hello\r\nworld  x\r\n\r\nend")
	for _, c := range []struct {
		a, b Pos
		want string
	}{
		{Pos{0, 0}, Pos{3, 9}, "hello\nworld  x\n\nend"},
		{Pos{3, 9}, Pos{0, 0}, "hello\nworld  x\n\nend"}, // either order
		{Pos{0, 1}, Pos{0, 3}, "ell"},
		{Pos{0, 3}, Pos{1, 2}, "lo\nwor"},
		{Pos{1, 5}, Pos{1, 6}, ""},                           // blanks only: trailing, dropped
		{Pos{1, 4}, Pos{1, 7}, "d  x"},                       // inner blanks kept
		{Pos{-5, -5}, Pos{99, 99}, "hello\nworld  x\n\nend"}, // clamped
		{Pos{0, 0}, Pos{0, -3}, "h"},
	} {
		if got := textOf(tm, c.a, c.b); got != c.want {
			t.Errorf("Text(%v, %v) = %q, want %q", c.a, c.b, got, c.want)
		}
	}
	if tm.Lines() != 4 {
		t.Fatalf("Lines %d", tm.Lines())
	}
}

func TestTextWrapJoinedAndHardBreaks(t *testing.T) {
	tm := New(5, 4)
	tm.WriteString("abcdefgh\r\nxy")
	// the first row autowrapped: no newline between "abcde" and "fgh"
	if got := tm.Text(Pos{0, 0}, Pos{2, 4}); got != "abcdefgh\nxy" {
		t.Fatalf("got %q", got)
	}
	// blanks at the end of a wrapped row stay when text follows
	tm = New(4, 3)
	tm.WriteString("a   b") // "a   " wraps, then "b"
	if got := tm.Text(Pos{0, 0}, Pos{1, 3}); got != "a   b" {
		t.Fatalf("wrapped blanks: %q", got)
	}
	// but not when nothing follows in the selection
	if got := tm.Text(Pos{0, 0}, Pos{0, 3}); got != "a" {
		t.Fatalf("trailing blanks: %q", got)
	}
}

func TestTextWide(t *testing.T) {
	tm := New(6, 3)
	tm.WriteString("a日本b")
	if got := tm.Text(Pos{0, 0}, Pos{0, 5}); got != "a日本b" {
		t.Fatalf("got %q", got)
	}
	// from the tail of 日 (column 2): the character is taken whole
	if got := tm.Text(Pos{0, 2}, Pos{0, 3}); got != "日本" {
		t.Fatalf("from a tail: %q", got)
	}
	// to the head of 本 (column 3) includes it, to its tail too, once
	if got := tm.Text(Pos{0, 0}, Pos{0, 3}); got != "a日本" {
		t.Fatalf("to a head: %q", got)
	}
	// a spacer head writes nothing
	tm = New(3, 3)
	tm.WriteString("ab日c")
	if tm.main[0][2].Wide != spacerHead {
		t.Fatal("setup: no spacer head")
	}
	if got := tm.Text(Pos{0, 0}, Pos{1, 2}); got != "ab日c" {
		t.Fatalf("spacer head: %q", got)
	}
}

func TestTextHistoryAndLive(t *testing.T) {
	tm := New(8, 3)
	for i := 0; i < 6; i++ {
		tm.WriteString(string(rune('a'+i)) + "\r\n")
	}
	if tm.ScrollbackLen() != 4 || tm.Lines() != 7 {
		t.Fatalf("history %d lines %d", tm.ScrollbackLen(), tm.Lines())
	}
	if got := tm.Text(Pos{0, 0}, Pos{6, 7}); got != "a\nb\nc\nd\ne\nf\n" {
		t.Fatalf("got %q", got)
	}
	if got := tm.Text(Pos{3, 0}, Pos{4, 0}); got != "d\ne" {
		t.Fatalf("across the boundary: %q", got)
	}
	// a wrapped line that crossed into history stays joined
	tm = New(4, 2)
	tm.WriteString("abcdefghij\r\nz")
	if got := tm.Text(Pos{0, 0}, Pos{tm.Lines() - 1, 3}); got != "abcdefghij\nz" {
		t.Fatalf("wrap across history: %q", got)
	}
	// the view's offset does not matter
	tm.ScrollView(1)
	if got := tm.Text(Pos{0, 0}, Pos{tm.Lines() - 1, 3}); got != "abcdefghij\nz" {
		t.Fatalf("scrolled view: %q", got)
	}
}

func TestTextAltScreen(t *testing.T) {
	tm := New(6, 3)
	tm.WriteString("1\r\n2\r\n3\r\n4\r\n\x1b[?1049h\x1b[Halt\r\nrow2")
	if tm.Lines() != 3 {
		t.Fatalf("alt Lines %d, want the 3 rows", tm.Lines())
	}
	if got := tm.Text(Pos{0, 0}, Pos{99, 99}); got != "alt\nrow2\n" {
		t.Fatalf("alt text %q", got)
	}
	// wrap flags of the alternate screen
	tm.WriteString("\x1b[2;1Hxxxxxxyy")
	if got := tm.Text(Pos{1, 0}, Pos{2, 5}); got != "xxxxxxyy" {
		t.Fatalf("alt wrap: %q", got)
	}
	if got := tm.Text(Pos{0, 0}, Pos{2, 5}); got != "alt\nxxxxxxyy" {
		t.Fatalf("alt hard break: %q", got)
	}
	tm.WriteString("\x1b[?1049l")
	if tm.Lines() != tm.ScrollbackLen()+3 {
		t.Fatalf("main Lines %d", tm.Lines())
	}
	if got := tm.Text(Pos{0, 0}, Pos{0, 0}); got != "1" {
		t.Fatalf("main text after the alt screen: %q", got)
	}
}

func TestTextCap(t *testing.T) {
	old := MaxTextBytes
	defer func() { MaxTextBytes = old }()
	MaxTextBytes = 10
	tm := New(20, 5)
	tm.WriteString("0123456789abcdef\r\nsecond line")
	if got := tm.Text(Pos{0, 0}, Pos{4, 19}); got != "0123456789" {
		t.Fatalf("capped: %q", got)
	}
	// the cap falls inside a character: cut before it
	MaxTextBytes = 4
	tm = New(20, 5)
	tm.WriteString("日本")
	if got := tm.Text(Pos{0, 0}, Pos{0, 19}); got != "日" {
		t.Fatalf("cut at a boundary: %q", got)
	}
	// at the cap exactly, and one byte over
	MaxTextBytes = 4
	tm = New(20, 5)
	tm.WriteString("abcd\r\nabcde")
	if got := tm.Text(Pos{0, 0}, Pos{0, 19}); got != "abcd" {
		t.Fatalf("at the cap: %q", got)
	}
	if got := tm.Text(Pos{1, 0}, Pos{1, 19}); got != "abcd" {
		t.Fatalf("over the cap: %q", got)
	}
	// many lines: the walk stops at the cap instead of building the whole text
	MaxTextBytes = 64
	tm = New(10, 3)
	tm.SetScrollbackLimit(MaxScrollback)
	tm.WriteString(strings.Repeat("0123456789\r\n", 5000))
	var m0, m1 runtime.MemStats
	runtime.ReadMemStats(&m0)
	got := tm.Text(Pos{0, 0}, Pos{tm.Lines() - 1, 9})
	runtime.ReadMemStats(&m1)
	if len(got) != 64 || !utf8.ValidString(got) {
		t.Fatalf("len %d", len(got))
	}
	if d := m1.TotalAlloc - m0.TotalAlloc; d > 16<<10 {
		t.Fatalf("Text allocated %d bytes for a 64-byte result: the walk did not stop", d)
	}
}

func TestVersionBumps(t *testing.T) {
	tm := New(10, 4)
	v := tm.Version()
	if v == 0 {
		t.Fatal("a new Term has version 0")
	}
	steps := []struct {
		name string
		do   func()
	}{
		{"text", func() { tm.WriteString("hi") }},
		{"bytes", func() { tm.Write([]byte("yo")) }},
		{"cursor move", func() { tm.WriteString("\x1b[3;3H") }},
		{"cursor move bytes", func() { tm.Write([]byte("\x1b[1;1H")) }},
		{"cursor hide", func() { tm.WriteString("\x1b[?25l") }},
		{"mode", func() { tm.WriteString("\x1b[?2004h") }},
		{"resize", func() { tm.Resize(8, 4) }},
		{"scrollback", func() { tm.WriteString(strings.Repeat("x\r\n", 10)) }},
		{"scroll view", func() { tm.ScrollView(2) }},
		{"limit", func() { tm.SetScrollbackLimit(3) }},
		{"clear scrollback", func() { tm.ClearScrollback() }},
		{"alt screen", func() { tm.WriteString("\x1b[?1049h") }},
		{"newline mode", func() { tm.SetNewlineMode(true) }},
	}
	for _, s := range steps {
		s.do()
		if nv := tm.Version(); nv <= v {
			t.Errorf("%s: version %d did not grow from %d", s.name, nv, v)
		} else {
			v = nv
		}
	}
	// nothing changes: nothing bumps
	tm.SetNewlineMode(true)
	tm.Write(nil)
	tm.WriteString("")
	tm.WriteString("\x1b[5n") // a query that changes nothing
	if tm.Version() != v {
		t.Fatalf("version moved from %d to %d with no change", v, tm.Version())
	}
}

func TestNewlineMode(t *testing.T) {
	tm := New(10, 4)
	tm.WriteString("ab\ncd")
	if x, y, _ := tm.Cursor(); x != 4 || y != 1 {
		t.Fatalf("default LF: cursor %d,%d", x, y)
	}
	tm.SetNewlineMode(true)
	if !tm.NewlineMode() {
		t.Fatal("NewlineMode")
	}
	tm.WriteString("\n")
	if x, y, _ := tm.Cursor(); x != 0 || y != 2 {
		t.Fatalf("LNM LF: cursor %d,%d", x, y)
	}
	tm.WriteString("ab\x0bcd\x0c")
	if x, y, _ := tm.Cursor(); x != 0 || y != 3 {
		t.Fatalf("LNM VT FF: cursor %d,%d", x, y)
	}
	// IND is not a line feed
	tm = New(10, 4)
	tm.WriteString("\x1b[20hab\x1bD")
	if x, y, _ := tm.Cursor(); x != 2 || y != 1 {
		t.Fatalf("IND under LNM: cursor %d,%d", x, y)
	}
	var got string
	tm.SetReply(func(b []byte) { got += string(b) })
	tm.WriteString("\x1b[20$p")
	tm.WriteString("\x1b[20l\x1b[20$p")
	tm.WriteString("\x1b[4;20h\x1b[20$p\x1b[?20$p")
	if want := "\x1b[20;1$y\x1b[20;2$y\x1b[20;1$y\x1b[?20;0$y"; got != want {
		t.Fatalf("DECRQM %q, want %q", got, want)
	}
	if !tm.NewlineMode() {
		t.Fatal("CSI 4;20 h must set both")
	}
	tm.WriteString("\x1bc")
	if tm.NewlineMode() {
		t.Fatal("RIS must clear the new line mode")
	}
}

// checkText asserts that Text over the range stays inside its bound, on
// valid UTF-8, and agrees with the reverse order.
func checkText(t *testing.T, tm *Term, a, b Pos) {
	t.Helper()
	s := tm.Text(a, b)
	if len(s) > MaxTextBytes || !utf8.ValidString(s) {
		t.Fatalf("Text(%v, %v): %d bytes, valid %v", a, b, len(s), utf8.ValidString(s))
	}
	if r := tm.Text(b, a); r != s {
		t.Fatalf("Text is not symmetric: %q vs %q", s, r)
	}
	// a line holds at most Cols characters of 4 bytes, plus the break
	if most := (tm.Lines() + 1) * (4*tm.Cols() + 1); len(s) > most {
		t.Fatalf("Text longer than the selection can be: %d > %d", len(s), most)
	}
}

func FuzzText(f *testing.F) {
	for _, s := range damageSeeds {
		f.Add([]byte(s+strings.Repeat("line\r\n", 8)), uint8(10), uint8(5), int16(0), int16(0), int16(40), int16(9))
	}
	f.Add([]byte("日本語日本語日本語\r\n\x1b[?1049hx"), uint8(7), uint8(3), int16(2), int16(3), int16(-1), int16(500))
	f.Fuzz(func(t *testing.T, data []byte, cols, rows uint8, l0, c0, l1, c1 int16) {
		tm := New(int(cols)%40+1, int(rows)%20+1)
		tm.Write(data)
		checkText(t, tm, Pos{int(l0), int(c0)}, Pos{int(l1), int(c1)})
		tm.Resize(int(rows)%30+1, int(cols)%30+1)
		checkText(t, tm, Pos{int(l0), int(c0)}, Pos{int(l1), int(c1)})
		old := MaxTextBytes
		MaxTextBytes = int(c0)&63 + 1
		checkText(t, tm, Pos{0, 0}, Pos{tm.Lines(), tm.Cols()})
		MaxTextBytes = old
	})
}
