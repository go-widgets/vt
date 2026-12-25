package vt

import (
	"strings"
	"testing"
)

// feed writes s and turns a panic into a failure that names the input, so a
// bound that stops holding fails as an assertion about that input.
func feed(t *testing.T, tm *Term, s string) (ok bool) {
	t.Helper()
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("%q panicked: %v", s, r)
			ok = false
		}
	}()
	tm.WriteString(s)
	return true
}

// DirtySpan outside the screen is an empty span, never a panic.
func TestDirtySpanOutsideScreen(t *testing.T) {
	tm := New(4, 3)
	tm.WriteString("\x1b[2J")
	for _, y := range []int{-1, 3, 4, 1 << 20} {
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Errorf("DirtySpan(%d) panicked: %v", y, r)
				}
			}()
			if x0, x1 := tm.DirtySpan(y); x0 != 0 || x1 != 0 {
				t.Errorf("DirtySpan(%d) = [%d, %d), want [0, 0)", y, x0, x1)
			}
		}()
	}
}

// A wide character on a 1-column screen has no column for its tail, autowrap
// on or off. Ghostty (Terminal.print, the 1-wide branch) writes a blank narrow
// cell in the pen over what the cell held, does not move the cursor or wrap,
// and arms the pending wrap: the next character wraps with autowrap on and
// overwrites the cell with autowrap off. vt used to wrap at once, leaving a
// spacer head, with autowrap on, and to print nothing with autowrap off.
func TestWideOnOneColumnBlanks(t *testing.T) {
	ref := New(1, 1)
	ref.WriteString("\x1b[41;4mZ")
	pen := ref.Cell(0, 0)
	for _, c := range []struct {
		name, mode string
		autowrap   bool
	}{
		{"autowrap off", "\x1b[?7l", false},
		{"autowrap on", "", true},
	} {
		tm := New(1, 2)
		if !feed(t, tm, c.mode+"X\x1b[1;1H\x1b[41;4m日") {
			continue
		}
		cell := tm.Cell(0, 0)
		if cell.R != ' ' || cell.Wide != 0 || cell.FG != pen.FG || cell.BG != pen.BG || cell.A != pen.A {
			t.Errorf("%s: cell %+v, want a blank narrow cell in the pen %+v", c.name, cell, pen)
		}
		if x, y, _ := tm.Cursor(); x != 0 || y != 0 {
			t.Errorf("%s: cursor (%d,%d), want (0,0)", c.name, x, y)
		}
		if w := tm.wraps(); w[0] || w[1] {
			t.Errorf("%s: wrapped rows %v, want none", c.name, w)
		}
		if !feed(t, tm, "B") {
			continue
		}
		wantY := 0
		if c.autowrap {
			wantY = 1
		}
		if got := tm.Cell(wantY, 0); got.R != 'B' {
			t.Errorf("%s: row %d after B = %+v, want B", c.name, wantY, got)
		}
		if x, y, _ := tm.Cursor(); x != 0 || y != wantY {
			t.Errorf("%s: cursor after B (%d,%d), want (0,%d)", c.name, x, y, wantY)
		}
		if w := tm.wraps(); w[0] != c.autowrap {
			t.Errorf("%s: row 0 wrapped = %v after B, want %v", c.name, w[0], c.autowrap)
		}
	}
}

// ICH and DCH next to narrow characters, at the first and last columns and
// with a count reaching the edge, shift the row and split nothing.
func TestShiftNarrowEdges(t *testing.T) {
	for _, c := range []struct{ name, s, want string }{
		{"ICH at column 0", "\x1b[1;1H\x1b[@", " abcde"},
		{"ICH in the middle", "\x1b[1;3H\x1b[@", "ab cde"},
		{"ICH at the last column", "\x1b[1;6H\x1b[@", "abcde "},
		{"DCH at column 0", "\x1b[1;1H\x1b[P", "bcdef "},
		{"DCH in the middle", "\x1b[1;3H\x1b[P", "abdef "},
		{"DCH to the edge", "\x1b[1;4H\x1b[3P", "abc   "},
		{"DCH at the last column", "\x1b[1;6H\x1b[P", "abcde "},
	} {
		tm := New(6, 1)
		tm.WriteString("abcdef")
		if !feed(t, tm, c.s) {
			continue
		}
		if got := rowText(tm, 0); got != c.want {
			t.Errorf("%s: row %q, want %q", c.name, got, c.want)
		}
	}
}

// While the view is scrolled back, a live change is Full damage: the live rows
// are shown lower on the screen, or not at all, so a row index means nothing.
func TestDamageWhileViewScrolled(t *testing.T) {
	for _, s := range []string{"z", "\x1b[2;3r\x1b[2;1H\x1b[S", "\x1b[1;1H\x1b[P"} {
		tm := New(4, 3)
		tm.WriteString("1\r\n2\r\n3\r\n4\r\n5")
		if tm.ScrollView(1) != 1 {
			t.Fatal("setup: no history to scroll into")
		}
		tm.ClearDamage()
		if !feed(t, tm, s) {
			continue
		}
		if d := tm.Damage(); d != DamageFull {
			t.Errorf("%q: damage %d, want Full", s, d)
		}
		for y := range 3 {
			if x0, x1 := tm.DirtySpan(y); x0 != 0 || x1 != 4 {
				t.Errorf("%q: row %d span [%d, %d), want [0, 4)", s, y, x0, x1)
			}
		}
	}
	// once Full, output while scrolled back records nothing more per cell: the
	// screen is marked once, not once per character
	tm := New(80, 200)
	tm.WriteString("1\r\n2\r\n" + strings.Repeat("\n", 200))
	if tm.ScrollView(1) != 1 {
		t.Fatal("setup: no history to scroll into")
	}
	tm.ClearDamage()
	w := tm.Work()
	tm.WriteString(strings.Repeat("z", 50))
	if d := tm.Work() - w; d > 50+200 {
		t.Errorf("50 characters while scrolled back cost %d, want at most %d", d, 50+200)
	}
	// back on the live screen, damage is per row again
	tm = New(4, 3)
	tm.WriteString("1\r\n2\r\n3\r\n4\r\n5")
	tm.ScrollView(1)
	tm.ScrollView(-1)
	tm.ClearDamage()
	tm.WriteString("z")
	if d := tm.Damage(); d != DamagePartial {
		t.Errorf("live: damage %d, want Partial", d)
	}
}

// A row whose end ICH or DCH blanks no longer continues on the next row, so a
// resize does not join them (vt#8's fill cleared the flag; the shifts must too).
func TestShiftClearsWrapFlag(t *testing.T) {
	for _, c := range []struct {
		s    string
		wrap bool
	}{
		{"\x1b[1;1H\x1b[P", false},  // DCH: the end is blank
		{"\x1b[1;3H\x1b[3@", false}, // ICH up to the edge
		{"\x1b[1;3H\x1b[@", true},   // ICH short of it keeps the last cells
	} {
		tm := New(5, 3)
		tm.WriteString("abcdefghij")
		if !tm.wrapMain[0] {
			t.Fatal("setup: row 0 did not wrap")
		}
		if !feed(t, tm, c.s) {
			continue
		}
		if tm.wrapMain[0] != c.wrap {
			t.Errorf("%q: wrap %v, want %v", c.s, tm.wrapMain[0], c.wrap)
		}
	}
}
