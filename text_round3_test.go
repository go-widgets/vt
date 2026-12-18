package vt

import (
	"math"
	"testing"
)

// ViewPos clamps before doing arithmetic: no overflow onto the oldest line.
func TestViewPosClampsHugeValues(t *testing.T) {
	tm := New(10, 3)
	for i := 0; i < 20; i++ {
		tm.WriteString("line\r\n")
	}
	for _, alt := range []bool{false, true} {
		if alt {
			tm.WriteString("\x1b[?1049h")
		}
		base := 0
		if !alt {
			base = tm.ScrollbackLen()
		}
		cases := []struct {
			row, col int
			want     Pos
		}{
			{math.MaxInt, math.MaxInt, Pos{base + 2, 9}},
			{math.MinInt, math.MinInt, Pos{base, 0}},
			{math.MaxInt, math.MinInt, Pos{base + 2, 0}},
			{math.MinInt, math.MaxInt, Pos{base, 9}},
		}
		for _, c := range cases {
			if got := tm.ViewPos(c.row, c.col); got != c.want {
				t.Fatalf("alt=%v ViewPos(%d,%d) = %v, want %v", alt, c.row, c.col, got, c.want)
			}
		}
	}
}

// Evicted counts lines leaving the numbering with no history to take them.
func TestEvictedLimitZero(t *testing.T) {
	tm := New(10, 3)
	tm.SetScrollbackLimit(0)
	e := tm.Evicted()
	tm.WriteString("a\r\nb\r\nc\r\nd\r\ne")
	if got := tm.Evicted() - e; got != 2 {
		t.Fatalf("limit 0: evicted grew by %d, want 2", got)
	}
}

// Documented non-events: a partial region and the alternate screen scroll
// without Evicted moving, but Version does.
func TestEvictedStaysOnPartialRegionAndAlt(t *testing.T) {
	tm := New(10, 5)
	tm.WriteString("1\r\n2\r\n3\r\n4\r\n5\x1b[2;4r\x1b[4;1H")
	e, v := tm.Evicted(), tm.Version()
	tm.WriteString("\n\n")
	if tm.Evicted() != e || tm.ScrollbackLen() != 0 {
		t.Fatalf("partial region: evicted %d (was %d), history %d", tm.Evicted(), e, tm.ScrollbackLen())
	}
	if tm.Version() == v {
		t.Fatal("partial region scroll did not bump Version")
	}
	tm.WriteString("\x1b[?1049h")
	e, v = tm.Evicted(), tm.Version()
	tm.WriteString("x\r\ny\r\nz\r\nw\r\nv\r\nu\r\nt")
	if tm.Evicted() != e {
		t.Fatalf("alt screen: evicted moved %d -> %d", e, tm.Evicted())
	}
	if tm.Version() == v {
		t.Fatal("alt screen scroll did not bump Version")
	}
}

// A concealed wide character takes two columns, so it copies as two blanks.
func TestTextHiddenWide(t *testing.T) {
	tm := New(20, 1)
	tm.WriteString("a\x1b[8m日\x1b[28mb")
	if got := tm.Text(Pos{0, 0}, Pos{0, 19}); got != "a  b" {
		t.Fatalf("got %q", got)
	}
	tm.WriteString("\x1b[1;1H\x1b[2Ka \x1b[8m日\x1b[28mb")
	if got := tm.Text(Pos{0, 0}, Pos{0, 19}); got != "a   b" {
		t.Fatalf("with a space: %q", got)
	}
}

// Soft hyphen and the prepended concatenation marks are visible: width 1.
func TestWidthSoftHyphenAndPrepend(t *testing.T) {
	for _, r := range []rune{0xad, 0x600, 0x605, 0x6dd, 0x70f, 0x890, 0x891, 0x8e2, 0x110bd, 0x110cd} {
		if Width(r) != 1 {
			t.Fatalf("Width(%U) = %d, want 1", r, Width(r))
		}
	}
	for _, r := range []rune{0x202a, 0x202e, 0x2066, 0x2069, 0x200b, 0x61c, 0xfeff} {
		if Width(r) != 0 {
			t.Fatalf("Width(%U) = %d, want 0", r, Width(r))
		}
	}
}
