package vt

import "testing"

// Shifting a row (ICH, DCH, insert mode) or narrowing the screen never cuts a
// wide character in two, never blanks a cell the shift moved, and the damage
// covers every cell that changed. The first two cases lost the 'd' and blanked
// the moved character when the tail fill widened over a stale tail.
func TestShiftKeepsWidePairs(t *testing.T) {
	for _, c := range []struct {
		name, setup, s, want string
	}{
		{"DCH 2 before a wide", "abc日d\x1b[1;1H", "\x1b[2P", "c日d  "},
		{"DCH moves a wide to the edge", "abcd日\x1b[1;1H", "\x1b[P", "bcd日 "},
		{"DCH on the tail", "a日bcd\x1b[1;3H", "\x1b[P", "a bcd "},
		{"DCH cuts a wide at its far end", "a日bcd\x1b[1;1H", "\x1b[2P", " bcd  "},
		{"ICH on the tail", "a日bcd\x1b[1;3H", "\x1b[@", "a   bc"},
		{"ICH pushes a wide off the edge", "abcd日\x1b[1;1H", "\x1b[@", " abcd "},
		{"IRM pushes a wide off the edge", "abcd日\x1b[1;1H\x1b[4h", "x", "xabcd "},
		{"IRM on the tail", "a日bcd\x1b[1;3H\x1b[4h", "x", "a x bc"},
		{"IRM wide pushes a wide off", "abc日\x1b[1;1H\x1b[4h", "語", "語abc "},
	} {
		tm := New(6, 1)
		tm.WriteString(c.setup)
		tm.ClearDamage()
		checkDamage(t, tm, []byte(c.s))
		if got := rowText(tm, 0); got != c.want {
			t.Fatalf("%s: row %q, want %q", c.name, got, c.want)
		}
	}
}

// Narrowing the screen through the middle of a wide character: the main screen
// reflows it to the next row behind a spacer head (vt#8), the alternate screen,
// cropped, blanks its head.
func TestResizeCutsWide(t *testing.T) {
	tm := New(6, 2)
	tm.WriteString("abcd日")
	tm.Resize(5, 2)
	checkWidePairs(t, tm, []byte("main 6 -> 5"))
	if c := tm.Cell(0, 4); c.R != ' ' || c.Wide != spacerHead {
		t.Fatalf("main: column 4 is %+v, want a spacer head", c)
	}
	if c := tm.Cell(1, 0); c.R != '日' || c.Wide != 1 {
		t.Fatalf("main: row 1 starts with %+v, want 日", c)
	}

	tm = New(6, 2)
	tm.WriteString("\x1b[?1049habcd日")
	tm.Resize(5, 2)
	checkWidePairs(t, tm, []byte("alt 6 -> 5"))
	if c := tm.Cell(0, 4); c.R != ' ' || c.Wide != 0 {
		t.Fatalf("alt: column 4 is %+v, want blank", c)
	}
}

// rowText is row y as text, a wide tail and an empty cell read as nothing and
// a space.
func rowText(tm *Term, y int) string {
	var b []rune
	for x := 0; x < tm.Cols(); x++ {
		switch c := tm.Cell(y, x); {
		case c.Wide == 2:
		case c.R == 0:
			b = append(b, ' ')
		default:
			b = append(b, c.R)
		}
	}
	return string(b)
}

// Erasing either half of a wide character erases both, and the damage covers
// both: no head is left without its tail outside the span.
func TestEraseHalfOfWide(t *testing.T) {
	for _, c := range []struct {
		name, s  string
		x0, x1   int
		blankCol int
	}{
		{"EL from the tail", "\x1b[1;2H\x1b[K", 0, 6, 0},
		{"EL to the head", "\x1b[1;1H\x1b[1K", 0, 2, 1},
		{"ECH on the head", "\x1b[1;1H\x1b[X", 0, 2, 1},
	} {
		tm := New(6, 1)
		tm.WriteString("日bcd")
		tm.ClearDamage()
		tm.WriteString(c.s)
		if x0, x1 := tm.DirtySpan(0); x0 != c.x0 || x1 != c.x1 {
			t.Fatalf("%s: span [%d, %d), want [%d, %d)", c.name, x0, x1, c.x0, c.x1)
		}
		for x := 0; x < 2; x++ {
			if cell := tm.Cell(0, x); cell.R != ' ' || cell.Wide != 0 {
				t.Fatalf("%s: column %d is %+v, want blank (other half %d)", c.name, x, cell, c.blankCol)
			}
		}
	}
}

// TestSplitKeepsBackground draws a wide character on a red background, resets
// the colours, then cuts the pair. The half that is blanked in place keeps
// the red it was drawn on, as an erase of that cell would not.
func TestSplitKeepsBackground(t *testing.T) {
	red := Indexed(1)
	for _, c := range []struct {
		name string
		in   string
		xs   []int
	}{
		// the head stays at 0, the blanked tail is shifted to 2
		{"ICH at the tail", "\x1b[41m日\x1b[m\x1b[1;2H\x1b[@", []int{0, 2}},
		{"DCH at the tail", "\x1b[41m日\x1b[m\x1b[1;2H\x1b[P", []int{0}},
		{"ICH pushing the tail off the edge", "\x1b[1;5H\x1b[41m日\x1b[m\x1b[1;1H\x1b[@", []int{5}},
	} {
		tm := New(6, 1)
		tm.WriteString(c.in)
		for _, x := range c.xs {
			if cell := tm.Cell(0, x); cell.R != ' ' || cell.Wide != 0 || cell.BG != red {
				t.Errorf("%s: column %d is %+v, want a blank on %v", c.name, x, cell, red)
			}
		}
	}
}

// TestSplitWideColumnZero hands splitWide a tail at column 0, which no stream
// can make: there is no head before it to blank, and it must say so rather
// than index column -1.
func TestSplitWideColumnZero(t *testing.T) {
	tm := New(4, 1)
	tm.g[0][0] = Cell{Wide: 2}
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("splitWide at column 0 panicked: %v", r)
		}
	}()
	if tm.splitWide(0, 0) {
		t.Fatal("splitWide split a tail at column 0, which has no head")
	}
	if tm.g[0][0] != (Cell{Wide: 2}) {
		t.Fatalf("column 0 changed to %+v", tm.g[0][0])
	}
}
