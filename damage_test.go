package vt

import (
	"slices"
	"testing"
)

// The damage oracle: after any write, every cell that changed lies inside its
// row's DirtySpan (over-reporting is allowed, missing a cell is a defect), and
// Damage, DirtyRows and DirtySpan agree with one another.

func snapGrid(tm *Term) [][]Cell {
	g := make([][]Cell, tm.Rows())
	for y := range g {
		g[y] = make([]Cell, tm.Cols())
		for x := range g[y] {
			g[y][x] = tm.Cell(y, x)
		}
	}
	return g
}

// checkDamage writes chunk and checks the damage it leaves against the cells
// it changed, then clears the damage.
func checkDamage(t *testing.T, tm *Term, chunk []byte) {
	t.Helper()
	before := snapGrid(tm)
	func() {
		defer func() {
			if r := recover(); r != nil {
				t.Fatalf("%q panicked: %v", chunk, r)
			}
		}()
		tm.Write(chunk)
	}()
	after := snapGrid(tm)
	for y := range after {
		x0, x1 := tm.DirtySpan(y)
		if x0 < 0 || x0 > x1 || x1 > tm.Cols() {
			t.Fatalf("row %d: span [%d, %d) outside 0..%d after %q", y, x0, x1, tm.Cols(), chunk)
		}
		if y >= len(before) {
			continue
		}
		for x := range after[y] {
			if x < len(before[y]) && before[y][x] != after[y][x] && (x < x0 || x >= x1) {
				t.Fatalf("row %d col %d changed (%+v -> %+v) after %q outside its span [%d, %d)", y, x, before[y][x], after[y][x], chunk, x0, x1)
			}
		}
	}
	checkConsistent(t, tm)
	checkWidePairs(t, tm, chunk)
	tm.ClearDamage()
	if tm.Damage() != DamageNone || len(tm.DirtyRows(nil)) != 0 {
		t.Fatalf("damage left after ClearDamage: %v, rows %v", tm.Damage(), tm.DirtyRows(nil))
	}
}

// checkWidePairs: every wide head (Wide 1) has its tail (Wide 2) on its right
// and every tail its head on its left. A half left alone is drawn by no one or
// by two, and the damage oracle cannot see it when the orphan's own cell did
// not change.
func checkWidePairs(t *testing.T, tm *Term, chunk []byte) {
	t.Helper()
	for y := 0; y < tm.Rows(); y++ {
		for x := 0; x < tm.Cols(); x++ {
			switch tm.Cell(y, x).Wide {
			case 1:
				if x+1 >= tm.Cols() || tm.Cell(y, x+1).Wide != 2 {
					t.Fatalf("row %d col %d: wide head without its tail after %q", y, x, chunk)
				}
			case 2:
				if x == 0 || tm.Cell(y, x-1).Wide != 1 {
					t.Fatalf("row %d col %d: wide tail without its head after %q", y, x, chunk)
				}
			}
		}
	}
}

// checkConsistent: DirtyRows is exactly the rows with a non-empty span, and
// Damage is Partial when some row is dirty and the damage is not Full.
func checkConsistent(t *testing.T, tm *Term) {
	t.Helper()
	var want []int
	for y := 0; y < tm.Rows(); y++ {
		if x0, x1 := tm.DirtySpan(y); x1 > x0 {
			want = append(want, y)
		}
	}
	if got := tm.DirtyRows(nil); !slices.Equal(got, want) {
		t.Fatalf("DirtyRows %v, rows with a span %v", got, want)
	}
	switch d := tm.Damage(); {
	case d == DamageFull:
	case d == DamagePartial && len(want) == 0:
		t.Fatalf("Partial damage with no dirty row")
	case d == DamageNone && len(want) != 0:
		t.Fatalf("no damage with dirty rows %v", want)
	}
}

var damageSeeds = []string{
	"hello\r\nworld", "\x1b[1;31mred\x1b[0m", "\x1b[38;2;1;2;3m\x1b[48;5;9mx",
	"\x1b[2J\x1b[H\x1b[3;5r\x1b[10S\x1b[10T", "\x1b[?1049h\x1b[10@\x1b[10P\x1b[10L\x1b[10M\x1b[?1049l",
	"\x1b(0qqq\x0e\x0f\x1b#8\x1bc", "日本語\x1b[3b", "\x1b[5X\x1b[2K\x1b[1J", "abc\x1b[D\x1b[4h日\x1b[4l",
	"\x1b[?47h\x1b[?47l\x1b[?1047h\x1b[?1047l", "\x1b[?5h\x1b[?5l", "\x1b[3;1H\x1b[2;4r\x1b[?6hX\x1bD\x1bM\x1bE",
	"abcdef\x1b[1;3H\x1b[2@", "abcdef\x1b[1;2H\x1b[2P", "ab日c\x1b[1;4Hx", "日本\x1b[1;2Hx", "日本\x1b[1;1H語",
	"\x1b[4habcdef\x1b[1;2H日", "\x1b[?7l0123456789日",
	"abcdefg日h\x1b[1;1H\x1b[7P", "abcdefgh日\x1b[1;1H\x1b[@", "a日bcd\x1b[1;3H\x1b[P\x1b[1;1H\x1b[4h語",
}

func FuzzDamage(f *testing.F) {
	for _, s := range damageSeeds {
		f.Add([]byte(s), uint8(10), uint8(5), uint8(3))
	}
	f.Fuzz(func(t *testing.T, data []byte, cols, rows, split uint8) {
		tm := New(int(cols)%40+1, int(rows)%20+1)
		tm.ClearDamage()
		n := int(split)%7 + 1
		for i := 0; i < len(data); i += n {
			checkDamage(t, tm, data[i:min(i+n, len(data))])
		}
	})
}

// TestDamageSeeds runs the oracle on the seeds byte by byte and whole, so it
// holds on every `go test`, not only under -fuzz.
func TestDamageSeeds(t *testing.T) {
	for _, s := range damageSeeds {
		for _, n := range []int{1, len(s)} {
			tm := New(10, 5)
			tm.ClearDamage()
			for i := 0; i < len(s); i += n {
				checkDamage(t, tm, []byte(s[i:min(i+n, len(s))]))
			}
		}
	}
}

func TestDamageStates(t *testing.T) {
	tm := New(10, 5)
	if tm.Damage() != DamageFull {
		t.Fatalf("a new screen: %v, want Full", tm.Damage())
	}
	tm.ClearDamage()
	if tm.Damage() != DamageNone {
		t.Fatalf("after ClearDamage: %v", tm.Damage())
	}
	tm.WriteString("\x1b[2;4H\x1b[?25l") // cursor only: not damage
	if tm.Damage() != DamageNone {
		t.Fatalf("a cursor move: %v, want None", tm.Damage())
	}
	tm.WriteString("ab")
	if d, rows := tm.Damage(), tm.DirtyRows(nil); d != DamagePartial || !slices.Equal(rows, []int{1}) {
		t.Fatalf("two characters: %v rows %v", d, rows)
	}
	if x0, x1 := tm.DirtySpan(1); x0 != 3 || x1 != 5 {
		t.Fatalf("span [%d, %d), want [3, 5)", x0, x1)
	}
	tm.WriteString("\x1b[2;2Hx") // widens the span to the left
	if x0, x1 := tm.DirtySpan(1); x0 != 1 || x1 != 5 {
		t.Fatalf("widened span [%d, %d), want [1, 5)", x0, x1)
	}
	if d := tm.TakeDirty(); !slices.Equal(d, []int{1}) || tm.Damage() != DamageNone {
		t.Fatalf("TakeDirty %v, then %v", d, tm.Damage())
	}
	for _, s := range []string{"\x1b[5;1H\n", "\x1b[1;1H\x1bM", "\x1b[S", "\x1b[T", "\x1b[L", "\x1b[M", "\x1bc", "\x1b[?1049h"} {
		tm.ClearDamage()
		tm.WriteString(s)
		if tm.Damage() != DamageFull {
			t.Fatalf("%q: %v, want Full", s, tm.Damage())
		}
	}
	// a scroll inside margins: Partial, the region's rows marked whole
	for _, s := range []string{"\x1b[2;3r\x1b[3;1H\n", "\x1b[2;3r\x1b[2;1H\x1bM", "\x1b[1;4r\x1b[S", "\x1b[2;5r\x1b[T"} {
		tm.WriteString("\x1bc")
		tm.ClearDamage()
		tm.WriteString(s)
		if tm.Damage() != DamagePartial {
			t.Fatalf("%q: %v, want Partial", s, tm.Damage())
		}
		for _, y := range tm.DirtyRows(nil) {
			if x0, x1 := tm.DirtySpan(y); x0 != 0 || x1 != tm.Cols() {
				t.Fatalf("%q: row %d span [%d, %d), want whole", s, y, x0, x1)
			}
		}
	}
	tm.ClearDamage()
	tm.Resize(12, 6)
	if tm.Damage() != DamageFull || len(tm.DirtyRows(nil)) != 6 {
		t.Fatalf("Resize: %v rows %v", tm.Damage(), tm.DirtyRows(nil))
	}
	tm.TakeDirty()
	if tm.Damage() != DamageNone {
		t.Fatalf("TakeDirty left %v", tm.Damage())
	}
}

func TestDamageAllocs(t *testing.T) {
	tm := New(80, 24)
	dst := make([]int, 0, tm.Rows())
	tm.ClearDamage()
	if n := testing.AllocsPerRun(100, func() {
		tm.WriteString("x")
		dst = tm.DirtyRows(dst)
		_ = tm.Damage()
		_, _ = tm.DirtySpan(0)
		tm.ClearDamage()
	}); n != 0 {
		t.Fatalf("steady-state damage cycle: %v allocs, want 0", n)
	}
}
