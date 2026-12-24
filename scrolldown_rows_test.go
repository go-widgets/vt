package vt

import (
	"math/rand"
	"reflect"
	"testing"
)

// refScrollDown is the copying scrollDown that the row rotation replaced: the
// oracle the differential tests hold the rotation against.
func (t *Term) refScrollDown(top, bot, n int) {
	n = min(n, bot-top+1)
	t.scrolled(top, bot)
	w := t.wraps()
	for y := bot; y >= top+n; y-- {
		copy(t.g[y], t.g[y-n])
		w[y] = w[y-n]
	}
	t.markRows(top+n, bot+1)
	for y := top; y < top+n; y++ {
		t.fill(y, 0, t.cols)
	}
	t.work += uint64((bot - top + 1) * t.cols)
}

// TestScrollDownRotationMatchesCopy is TestScrollUpRotationMatchesCopy for
// scrollDown: the same stream into two terminals, one scrolled down by the
// rotation, the other by the copying oracle, then more of the stream; cells,
// wrap flags, damage, work, history, Version, Epoch, view and selection must
// agree. History is kept (50 lines) or not (0).
func TestScrollDownRotationMatchesCopy(t *testing.T) {
	for _, limit := range []int{50, 0} {
		for seed := int64(1); seed <= 40; seed++ {
			in := scrollRowsInput(seed, 3000)
			for _, alt := range []bool{false, true} {
				a, b := New(30, 12), New(30, 12)
				a.SetScrollbackLimit(limit)
				b.SetScrollbackLimit(limit)
				a.Write(in)
				b.Write(in)
				if alt {
					a.Write([]byte("\x1b[?1049h" + string(in[:600])))
					b.Write([]byte("\x1b[?1049h" + string(in[:600])))
				}
				r := rand.New(rand.NewSource(seed))
				top := r.Intn(12)
				bot := top + r.Intn(12-top)
				n := 1 + r.Intn(14)
				a.ClearDamage()
				b.ClearDamage()
				a.scrollDown(top, bot, n)
				b.refScrollDown(top, bot, n)
				sa, sb := stateOf(a), stateOf(b)
				if !reflect.DeepEqual(sa, sb) {
					t.Fatalf("limit %d seed %d alt=%v scrollDown(%d,%d,%d): rotation and copy differ in %s", limit, seed, alt, top, bot, n, sa.differs(sb))
				}
				a.Write(in[:800])
				b.Write(in[:800])
				if !reflect.DeepEqual(stateOf(a), stateOf(b)) {
					t.Fatalf("limit %d seed %d alt=%v: the screens diverge after the scroll", limit, seed, alt)
				}
			}
		}
	}
}

// TestScrollRotationMatchesCopyWithoutHistory runs scrollUp against its
// oracle with history off, the configuration of the benchmark, where
// scrollback.push returns before measuring the line.
func TestScrollRotationMatchesCopyWithoutHistory(t *testing.T) {
	for seed := int64(1); seed <= 40; seed++ {
		in := scrollRowsInput(seed, 3000)
		a, b := New(30, 12), New(30, 12)
		a.SetScrollbackLimit(0)
		b.SetScrollbackLimit(0)
		a.Write(in)
		b.Write(in)
		r := rand.New(rand.NewSource(seed))
		top := r.Intn(12)
		bot := top + r.Intn(12-top)
		n := 1 + r.Intn(14)
		a.ClearDamage()
		b.ClearDamage()
		a.scrollUp(top, bot, n)
		b.refScrollUp(top, bot, n)
		if sa, sb := stateOf(a), stateOf(b); !reflect.DeepEqual(sa, sb) {
			t.Fatalf("seed %d scrollUp(%d,%d,%d): differ in %s", seed, top, bot, n, sa.differs(sb))
		}
	}
}

// TestScrollDownScenarios holds scrollDown to its oracle on the cases the
// damage contract singles out: rows equal to those they replace, blank or
// non-blank rows blanked at the top, a partial region, a view scrolled back,
// a selection.
func TestScrollDownScenarios(t *testing.T) {
	setups := map[string]string{
		"equal rows":      "\x1b[H" + "same\r\nsame\r\nsame\r\nsame\r\nsame\r\nsame",
		"blank below":     "\x1b[Htop\r\nmid\r\nmid\r\n\r\n\r\n\r\n",
		"blank above":     "\x1b[H\r\n\r\n\r\nx\r\ny\r\nz",
		"all blank":       "\x1b[H\x1b[2J",
		"styled":          "\x1b[H\x1b[41mA\r\n\x1b[42mB\r\n\x1b[0mC\r\nD\r\nE\r\nF",
		"wide":            "\x1b[H漢字\r\n\x1b[2C漢\r\nabc\r\n",
		"wrapped":         "\x1b[Habcdefghijklmnopqrstuvwxyz",
		"history + moves": "1\r\n2\r\n3\r\n4\r\n5\r\n6\r\n7\r\n8\r\n9\r\n",
	}
	type scroll struct{ top, bot, n int }
	scrolls := []scroll{{0, 5, 1}, {1, 2, 1}, {1, 2, 2}, {1, 2, 5}, {1, 5, 2}, {0, 5, 6}, {2, 2, 1}, {0, 3, 3}, {0, 5, 2}}
	for name, setup := range setups {
		for _, back := range []int{0, 2} {
			for _, sel := range []bool{false, true} {
				for _, full := range []bool{false, true} {
					for _, sc := range scrolls {
						a, b := New(8, 6), New(8, 6)
						for _, tm := range []*Term{a, b} {
							tm.SetScrollbackLimit(20)
							tm.WriteString("h1\r\nh2\r\nh3\r\nh4\r\n" + setup)
							if back > 0 {
								tm.ScrollView(back)
							}
							if sel {
								tm.SetSelection(Pos{Line: 1, Col: 0}, Pos{Line: 3, Col: 3})
							}
							tm.ClearDamage()
							if full {
								tm.markAll()
							}
						}
						a.scrollDown(sc.top, sc.bot, sc.n)
						b.refScrollDown(sc.top, sc.bot, sc.n)
						if sa, sb := stateOf(a), stateOf(b); !reflect.DeepEqual(sa, sb) {
							t.Fatalf("%s back=%d sel=%v full=%v scrollDown%+v: differ in %s", name, back, sel, full, sc, sa.differs(sb))
						}
					}
				}
			}
		}
	}
}

// TestScrollUpUnderFullMatchesCopy holds scrollUp to its oracle when the
// damage is Full before the scroll, the case where it skips comparing the
// vacated rows with a blank: region and whole-screen scrolls, scrolled-back
// view or not, selection or not.
func TestScrollUpUnderFullMatchesCopy(t *testing.T) {
	type scroll struct{ top, bot, n int }
	scrolls := []scroll{{0, 5, 1}, {1, 2, 1}, {1, 2, 5}, {1, 5, 2}, {0, 5, 6}, {2, 2, 1}}
	for _, setup := range []string{"\x1b[Hsame\r\nsame\r\nx\r\n\r\n", "\x1b[H\x1b[2J", "\x1b[H\x1b[41mA\r\nB\r\nC"} {
		for _, back := range []int{0, 2} {
			for _, sel := range []bool{false, true} {
				for _, sc := range scrolls {
					a, b := New(8, 6), New(8, 6)
					for _, tm := range []*Term{a, b} {
						tm.SetScrollbackLimit(20)
						tm.WriteString("h1\r\nh2\r\nh3\r\nh4\r\n" + setup)
						if back > 0 {
							tm.ScrollView(back)
						}
						if sel {
							tm.SetSelection(Pos{Line: 1, Col: 0}, Pos{Line: 3, Col: 3})
						}
						tm.ClearDamage()
						tm.markAll()
					}
					a.scrollUp(sc.top, sc.bot, sc.n)
					b.refScrollUp(sc.top, sc.bot, sc.n)
					if sa, sb := stateOf(a), stateOf(b); !reflect.DeepEqual(sa, sb) {
						t.Fatalf("%q back=%d sel=%v scrollUp%+v: differ in %s", setup, back, sel, sc, sa.differs(sb))
					}
				}
			}
		}
	}
}

// TestScrollDownKeepsEveryRowItsOwn scrolls down repeatedly inside and across
// a region while the view is scrolled back: no row backs two places, and the
// history lines held before never change.
func TestScrollDownKeepsEveryRowItsOwn(t *testing.T) {
	tm := New(8, 6)
	tm.SetScrollbackLimit(30)
	for i := 0; i < 12; i++ {
		tm.WriteString("line" + string(rune('a'+i)) + "\r\n")
	}
	tm.ScrollView(3)
	var held [][]Cell
	for i := 0; i < tm.ScrollbackLen(); i++ {
		held = append(held, append([]Cell(nil), tm.ScrollbackLine(i)...))
	}
	for i := 0; i < 40; i++ {
		tm.scrollDown(i%3, 5-i%2, 1+i%3)
		tm.WriteString("\x1b[2;1Hnew\x1b[1;1Htop")
		seen := map[*Cell]bool{}
		for _, p := range rowStorage(tm) {
			if seen[p] {
				t.Fatalf("scroll %d: a row backs two places", i)
			}
			seen[p] = true
		}
	}
	for i, want := range held {
		if !reflect.DeepEqual(tm.ScrollbackLine(i), want) {
			t.Fatalf("history line %d changed", i)
		}
	}
}

// TestPushWithoutHistory: with a limit of 0, push takes no line, counts each
// one evicted, and drops any line held (set up here behind SetScrollbackLimit's
// back, which would have dropped them itself), as the measuring push did.
func TestPushWithoutHistory(t *testing.T) {
	var s scrollback
	s.limit = 5
	row := []Cell{{R: 'a'}, {R: ' '}, {R: ' '}}
	for i := 0; i < 3; i++ {
		s.push(row, false)
	}
	if s.n != 3 || s.evicted != 0 {
		t.Fatalf("setup: n=%d evicted=%d", s.n, s.evicted)
	}
	s.limit = 0
	s.push(row, false)
	if s.n != 0 || s.cells != 0 || s.evicted != 4 {
		t.Fatalf("after push at limit 0: n=%d cells=%d evicted=%d, want 0 0 4", s.n, s.cells, s.evicted)
	}
	s.push(row, true)
	if s.n != 0 || s.evicted != 5 {
		t.Fatalf("second push: n=%d evicted=%d, want 0 5", s.n, s.evicted)
	}
}

// TestScrollAllocatesNothing: once the scratch has grown, whole-screen and
// region scrolls up and down allocate nothing.
func TestScrollAllocatesNothing(t *testing.T) {
	tm := New(40, 20)
	tm.SetScrollbackLimit(0)
	tm.WriteString("some text\r\n")
	tm.scrollUp(0, 19, 20)
	tm.scrollDown(0, 19, 20)
	if a := testing.AllocsPerRun(100, func() {
		tm.scrollUp(0, 19, 1)
		tm.scrollUp(3, 9, 4)
		tm.scrollDown(0, 19, 2)
		tm.scrollDown(2, 15, 20)
	}); a != 0 {
		t.Fatalf("scrolls allocate %v times per run", a)
	}
}

// TestBlankRow fills rows of every length up to a few doublings.
func TestBlankRow(t *testing.T) {
	b := Cell{R: ' ', BG: 7}
	for n := 1; n <= 70; n++ { // length 0: TestBlankRowEmpty
		row := make([]Cell, n)
		for i := range row {
			row[i] = Cell{R: 'x', FG: Color(i)}
		}
		blankRow(row, b)
		if !rowIs(row, b) {
			t.Fatalf("len %d: not blank: %v", n, row)
		}
	}
	if rowIs([]Cell{{R: ' '}, {R: 'x'}}, Cell{R: ' '}) {
		t.Fatal("rowIs ignores a differing cell")
	}
}

// TestBlankRowEmpty asserts both sides of blankRow's empty-row guard: an
// empty row (nil, or a zero-length view of a live array) is left alone and
// does not panic, and the array behind a zero-length view is not written.
func TestBlankRowEmpty(t *testing.T) {
	b := Cell{R: ' ', BG: 7}
	backing := []Cell{{R: 'x'}, {R: 'y'}}
	for _, row := range [][]Cell{nil, {}, backing[:0], backing[1:1]} {
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("blankRow on a row of length 0 (cap %d) panicked: %v", cap(row), r)
				}
			}()
			blankRow(row, b)
		}()
	}
	if backing[0].R != 'x' || backing[1].R != 'y' {
		t.Fatalf("blankRow of a zero-length view wrote its array: %v", backing)
	}
	one := []Cell{{R: 'x'}}
	blankRow(one, b)
	if one[0] != b {
		t.Fatalf("blankRow of one cell: %v, want %v", one[0], b)
	}
}
