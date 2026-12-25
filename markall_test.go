package vt

import (
	"strings"
	"testing"
)

// wantFull fails unless the damage is Full and every row's span is whole.
func wantFull(t *testing.T, tm *Term, when string) {
	t.Helper()
	if d := tm.Damage(); d != DamageFull {
		t.Errorf("%s: damage %d, want Full", when, d)
	}
	for y := range tm.rows {
		if x0, x1 := tm.DirtySpan(y); x0 != 0 || x1 != tm.cols {
			t.Errorf("%s: row %d span [%d, %d), want [0, %d)", when, y, x0, x1, tm.cols)
		}
	}
}

// Under Full damage, damaging the whole screen again writes no span (one changed
// by hand stays as it is), while Version and Work still move. Once the damage is
// cleared it marks again.
func TestMarkAllOnceUnderFull(t *testing.T) {
	tm := New(7, 5)
	tm.ClearDamage()
	w, v := tm.Work(), tm.Version()
	tm.markAll()
	wantFull(t, tm, "first markAll")
	tm.dirty[2] = span{3, 4}
	tm.markAll()
	if s := tm.dirty[2]; s != (span{3, 4}) {
		t.Errorf("second markAll wrote row 2's span: %v", s)
	}
	if d := tm.Work() - w; d != 10 {
		t.Errorf("work moved by %d, want 10", d)
	}
	if d := tm.Version() - v; d != 2 {
		t.Errorf("version moved by %d, want 2", d)
	}
	tm.ClearDamage()
	tm.markAll()
	wantFull(t, tm, "after ClearDamage")
}

// A stream of resets (RIS) that damages a screen already Full still costs Work:
// a host that bounds a stream by Work must see it.
func TestResetsUnderFullCostWork(t *testing.T) {
	tm := New(80, 24)
	w := tm.Work()
	tm.WriteString(strings.Repeat("\x1bc", 100))
	if d := tm.Work() - w; d < 2400 {
		t.Errorf("100 resets: work %d, want at least 2400", d)
	}
}

// A reset (RIS) blanks every cell of both screens, so Work counts them, plus a
// damage record per row; New's own reset is not part of the stream and keeps
// costing only the rows.
func TestResetCountsBothScreens(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {1, 1}, {7, 5}} {
		cols, rows := size[0], size[1]
		tm := New(cols, rows)
		if w := tm.Work(); w != uint64(rows) {
			t.Errorf("New(%d, %d): work %d, want %d", cols, rows, w, rows)
		}
		for _, damaged := range []bool{false, true} {
			if !damaged {
				tm.ClearDamage()
			}
			w := tm.Work()
			tm.WriteString("\x1bc")
			want := uint64(2*cols*rows + rows)
			if d := tm.Work() - w; d != want {
				t.Errorf("%dx%d, damage Full before %v: one RIS cost %d, want %d", cols, rows, damaged, d, want)
			}
		}
	}
}

// A resize replaces the spans, so it marks them all even when the damage was
// Full before it: a larger, a smaller and a same-height screen.
func TestResizeUnderFullMarksNewSpans(t *testing.T) {
	for _, size := range [][2]int{{9, 8}, {3, 2}, {12, 5}} {
		tm := New(7, 5)
		tm.markAll()
		if !tm.Resize(size[0], size[1]) {
			t.Fatalf("Resize%v refused", size)
		}
		wantFull(t, tm, "after Resize")
	}
}
