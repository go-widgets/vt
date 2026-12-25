package vt

import "testing"

// With autowrap off, a wide character in the last column has no room: Ghostty
// (Terminal.print, "This is how xterm behaves") does not print it and leaves
// the cursor where it is. vt used to move it back one column and print it over
// the two last cells.
func TestWideCharWithoutAutowrapIsDropped(t *testing.T) {
	cases := []struct{ name, in string }{
		{"cursor in the last column", "\x1b[?7l\x1b[1;9HX\x1b[1;10HY\x1b[1;10H"},
		{"pending wrap consumed", "\x1b[?7l\x1b[1;9HXY"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tm := New(10, 2)
			tm.WriteString(c.in)
			tm.ClearDamage()
			tm.WriteString("中")
			if a, b := tm.g[0][8], tm.g[0][9]; a.R != 'X' || a.Wide != 0 || b.R != 'Y' || b.Wide != 0 {
				t.Errorf("cols 8-9 = %+v %+v, want X Y kept", a, b)
			}
			if x, y, _ := tm.Cursor(); x != 9 || y != 0 {
				t.Errorf("cursor = (%d,%d), want (9,0)", x, y)
			}
			if got := screen(tm); got != "        XY\n\n" {
				t.Errorf("screen = %q", got)
			}
			if d := tm.Damage(); d != DamageNone {
				t.Errorf("damage = %v, want none", d)
			}
		})
	}
}
