package vt

import "testing"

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

// Under Full damage, damaging the whole screen again touches no span: it costs
// no Work, and Version still moves. Once the damage is cleared it marks again.
func TestMarkAllOnceUnderFull(t *testing.T) {
	tm := New(7, 5)
	tm.ClearDamage()
	w, v := tm.Work(), tm.Version()
	tm.markAll()
	if d := tm.Work() - w; d != 5 {
		t.Errorf("first markAll: work %d, want 5", d)
	}
	wantFull(t, tm, "first markAll")
	w = tm.Work()
	tm.markAll()
	if d := tm.Work() - w; d != 0 {
		t.Errorf("second markAll: work %d, want 0", d)
	}
	if d := tm.Version() - v; d != 2 {
		t.Errorf("version moved by %d, want 2", d)
	}
	wantFull(t, tm, "second markAll")
	tm.ClearDamage()
	tm.markAll()
	wantFull(t, tm, "after ClearDamage")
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
