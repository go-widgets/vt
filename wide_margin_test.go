package vt

import "testing"

// A wide character that reaches the last column wraps, and the wrap is an
// index: at the bottom margin it scrolls the region, below the region on the
// last row it does not move. The expected screens follow Ghostty
// (Terminal.print's .wide branch, printWrap and index).
func TestWideCharAtBottomMargin(t *testing.T) {
	const wide = '中'
	// marked writes a letter at column 0 of every row, so that the rows a
	// scroll moves can be told apart.
	marked := func() *Term {
		tm := New(10, 6)
		for y := range 6 {
			tm.WriteString("\x1b[" + string(rune('1'+y)) + ";1H" + string(rune('a'+y)))
		}
		return tm
	}
	col0 := func(tm *Term) string {
		s := make([]rune, tm.rows)
		for y := range tm.rows {
			s[y] = tm.g[y][0].R
		}
		return string(s)
	}
	check := func(t *testing.T, tm *Term, rows string, headY, charY, sb int, wrapped []int) {
		t.Helper()
		if got := col0(tm); got != rows {
			t.Errorf("column 0 = %q, want %q", got, rows)
		}
		if c := tm.g[headY][9]; c.Wide != spacerHead {
			t.Errorf("row %d col 9 = %+v, want a spacer head", headY, c)
		}
		if c, d := tm.g[charY][0], tm.g[charY][1]; c.R != wide || c.Wide != 1 || d.Wide != 2 {
			t.Errorf("row %d cols 0-1 = %+v %+v, want the wide character", charY, c, d)
		}
		if x, y, _ := tm.Cursor(); x != 2 || y != charY {
			t.Errorf("cursor = (%d,%d), want (2,%d)", x, y, charY)
		}
		if n := tm.ScrollbackLen(); n != sb {
			t.Errorf("scrollback = %d lines, want %d", n, sb)
		}
		want := make([]bool, tm.rows)
		for _, y := range wrapped {
			want[y] = true
		}
		for y, w := range tm.wraps() {
			if w != want[y] {
				t.Errorf("row %d wrapped = %v, want %v", y, w, want[y])
			}
		}
	}

	t.Run("bottom of an inner region", func(t *testing.T) {
		tm := marked()
		tm.WriteString("\x1b[2;4r\x1b[4;10H" + string(wide))
		// rows 1..3 scroll: b leaves, d (with the head) moves up, row 3 is new
		check(t, tm, "acd"+string(wide)+"ef", 2, 3, 0, []int{2})
	})
	t.Run("bottom of a region at the top", func(t *testing.T) {
		tm := marked()
		tm.WriteString("\x1b[1;4r\x1b[4;10H" + string(wide))
		// rows 0..3 scroll: a goes to history, rows 4 and 5 stay
		check(t, tm, "bcd"+string(wide)+"ef", 2, 3, 1, []int{2})
	})
	t.Run("last row below the region", func(t *testing.T) {
		tm := marked()
		tm.WriteString("\x1b[2;4r\x1b[6;10H" + string(wide))
		// index does not move: the character lands at column 0 of the same row
		check(t, tm, "abcde"+string(wide), 5, 5, 0, []int{5})
	})
	t.Run("pending wrap at the bottom margin", func(t *testing.T) {
		tm := marked()
		tm.WriteString("\x1b[2;4r\x1b[4;10HZ" + string(wide))
		// the pending wrap indexes first; the character fits on the new row
		if c := tm.g[2][9]; c.R != 'Z' {
			t.Errorf("row 2 col 9 = %+v, want Z", c)
		}
		if c := tm.g[3][0]; c.R != wide || c.Wide != 1 {
			t.Errorf("row 3 col 0 = %+v, want the wide character", c)
		}
		if got := col0(tm); got != "acd"+string(wide)+"ef" {
			t.Errorf("column 0 = %q", got)
		}
	})
}
