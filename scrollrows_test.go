package vt

import (
	"fmt"
	"math/rand"
	"reflect"
	"testing"
)

// refScrollUp is the copying scrollUp that scrollUp's row rotation replaced:
// the oracle the differential test holds the rotation against.
func (t *Term) refScrollUp(top, bot, n int) {
	n = min(n, bot-top+1)
	t.scrolled(top, bot)
	w := t.wraps()
	for y := top; y <= bot-n; y++ {
		copy(t.g[y], t.g[y+n])
		w[y] = w[y+n]
	}
	t.markRows(top, bot-n+1)
	for y := bot - n + 1; y <= bot; y++ {
		t.fill(y, 0, t.cols)
	}
	t.selKeep = false
	t.work += uint64((bot - top + 1) * t.cols)
}

// scrollRowsInput is a deterministic stream of text, wide characters, SGR,
// cursor moves, margins, line insertion/deletion and screen switches.
func scrollRowsInput(seed int64, n int) []byte {
	r := rand.New(rand.NewSource(seed))
	var b []byte
	for len(b) < n {
		switch r.Intn(12) {
		case 0:
			b = fmt.Appendf(b, "\x1b[%d;%dH", 1+r.Intn(12), 1+r.Intn(30))
		case 1:
			b = fmt.Appendf(b, "\x1b[%dm", []int{0, 1, 4, 31, 42, 7}[r.Intn(6)])
		case 2:
			b = fmt.Appendf(b, "\x1b[%d;%dr", 1+r.Intn(6), 6+r.Intn(7))
		case 3:
			b = append(b, "\x1b[r"...)
		case 4:
			b = fmt.Appendf(b, "\x1b[%dL", 1+r.Intn(4))
		case 5:
			b = fmt.Appendf(b, "\x1b[%dM", 1+r.Intn(4))
		case 6:
			b = append(b, "\x1b[?1049h"...)
		case 7:
			b = append(b, "\x1b[?1049l"...)
		case 8:
			b = append(b, "漢字\r\n"...)
		default:
			for i := r.Intn(40); i > 0; i-- {
				b = append(b, byte('a'+r.Intn(26)))
			}
			if r.Intn(3) == 0 {
				b = append(b, "\r\n"...)
			}
		}
	}
	return b
}

type scrollState struct {
	cells   [][]Cell
	wraps   []bool
	damage  Damage
	rows    []int
	spans   [][2]int
	work    uint64
	x, y    int
	history [][]Cell

	version, epoch uint64
	view           int
	selFrom, selTo Pos
	selOn          bool
}

// differs names the fields of two states that are not equal.
func (s scrollState) differs(o scrollState) string {
	var names []string
	for name, same := range map[string]bool{
		"cells":     reflect.DeepEqual(s.cells, o.cells),
		"wraps":     reflect.DeepEqual(s.wraps, o.wraps),
		"damage":    s.damage == o.damage,
		"rows":      reflect.DeepEqual(s.rows, o.rows),
		"spans":     reflect.DeepEqual(s.spans, o.spans),
		"work":      s.work == o.work,
		"cursor":    s.x == o.x && s.y == o.y,
		"history":   reflect.DeepEqual(s.history, o.history),
		"version":   s.version == o.version,
		"epoch":     s.epoch == o.epoch,
		"view":      s.view == o.view,
		"selection": s.selFrom == o.selFrom && s.selTo == o.selTo && s.selOn == o.selOn,
	} {
		if !same {
			names = append(names, name)
		}
	}
	return fmt.Sprint(names)
}

func stateOf(tm *Term) scrollState {
	s := scrollState{wraps: append([]bool(nil), tm.wraps()...), damage: tm.Damage(), work: tm.Work()}
	s.x, s.y, _ = tm.Cursor()
	s.version, s.epoch, s.view = tm.Version(), tm.Epoch(), tm.ViewOffset()
	s.selFrom, s.selTo, s.selOn = tm.Selection()
	s.cells = snapGrid(tm)
	s.rows = tm.DirtyRows(nil)
	for y := 0; y < tm.Rows(); y++ {
		x0, x1 := tm.DirtySpan(y)
		s.spans = append(s.spans, [2]int{x0, x1})
	}
	for i := 0; i < tm.ScrollbackLen(); i++ {
		s.history = append(s.history, append([]Cell(nil), tm.ScrollbackLine(i)...))
	}
	return s
}

// TestScrollUpRotationMatchesCopy runs the same stream into two terminals,
// scrolls one with the rotation and the other with the copying oracle, and
// requires the same cells, wrap flags, damage, work and history, over whole
// screens and DECSTBM regions, for every n.
func TestScrollUpRotationMatchesCopy(t *testing.T) {
	for seed := int64(1); seed <= 40; seed++ {
		in := scrollRowsInput(seed, 3000)
		for _, alt := range []bool{false, true} {
			a, b := New(30, 12), New(30, 12)
			a.SetScrollbackLimit(50)
			b.SetScrollbackLimit(50)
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
			a.scrollUp(top, bot, n)
			b.refScrollUp(top, bot, n)
			sa, sb := stateOf(a), stateOf(b)
			if !reflect.DeepEqual(sa, sb) {
				t.Fatalf("seed %d alt=%v scrollUp(%d,%d,%d): rotation and copy differ in %s", seed, alt, top, bot, n, sa.differs(sb))
			}
			// the same stream goes on identically afterwards
			a.Write(in[:800])
			b.Write(in[:800])
			if !reflect.DeepEqual(stateOf(a), stateOf(b)) {
				t.Fatalf("seed %d alt=%v: the screens diverge after the scroll", seed, alt)
			}
		}
	}
}

// rowStorage lists the first cell address of every row the terminal and its
// history own: two equal addresses are one row shared.
func rowStorage(tm *Term) []*Cell {
	var p []*Cell
	for _, g := range [][][]Cell{tm.main, tm.alt} {
		for _, row := range g {
			p = append(p, &row[0])
		}
	}
	for i := 0; i < tm.ScrollbackLen(); i++ {
		if l := tm.ScrollbackLine(i); len(l) > 0 {
			p = append(p, &l[0])
		}
	}
	return p
}

// TestRowsAreNeverShared holds that no row backs two places (live screen,
// alternate screen, history) after scrolls, margins, insert/delete line and
// scroll down, and that history lines do not change when the screen is
// written afterwards.
func TestRowsAreNeverShared(t *testing.T) {
	for seed := int64(1); seed <= 30; seed++ {
		tm := New(30, 12)
		tm.SetScrollbackLimit(40)
		in := scrollRowsInput(seed, 6000)
		tm.Write(in)
		seen := map[*Cell]bool{}
		for _, p := range rowStorage(tm) {
			if seen[p] {
				t.Fatalf("seed %d: a row backs two places", seed)
			}
			seen[p] = true
		}
		tm.Write([]byte("\x1b[r\x1b[H\x1b[2J\x1b[12;1H"))
		for i := 0; i < 30; i++ {
			tm.Write([]byte("ZZZZZZZZ\x1b[1;1H\x1b[3L\x1b[2M\x1bM\n\n"))
		}
		seen = map[*Cell]bool{}
		for _, p := range rowStorage(tm) {
			if seen[p] {
				t.Fatalf("seed %d: a row backs two places after more scrolls", seed)
			}
			seen[p] = true
		}
	}
}

// TestHistoryKeepsItsLines scrolls a known screen into history, then writes
// over the live rows that moved: the history lines keep their text.
func TestHistoryKeepsItsLines(t *testing.T) {
	tm := New(10, 3)
	tm.SetScrollbackLimit(10)
	tm.WriteString("one\r\ntwo\r\nthree\r\nfour\r\nfive")
	want := []string{"one", "two"}
	for i, w := range want {
		if got := lineText(tm.ScrollbackLine(i)); got != w {
			t.Fatalf("history %d = %q, want %q", i, got, w)
		}
	}
	tm.WriteString("\x1b[H\x1b[2JXXXXXXXXXX\r\nYYYYYYYYYY\r\nZZZZZZZZZZ\r\nQQQQ")
	for i, w := range want {
		if got := lineText(tm.ScrollbackLine(i)); got != w {
			t.Fatalf("after overwrite history %d = %q, want %q", i, got, w)
		}
	}
}

func lineText(cells []Cell) string {
	var b []rune
	for _, c := range cells {
		b = append(b, c.R)
	}
	return string(b)
}

// TestWrapFlagsFollowTheirRows wraps a long line, scrolls it with delete
// line inside a region and checks the continuation flag moved with the row,
// and that Text joins the wrapped rows as before.
func TestWrapFlagsFollowTheirRows(t *testing.T) {
	tm := New(5, 6)
	tm.WriteString("\x1b[2;6r\x1b[2;1Habcdefghijkl") // rows 1,2 continue; row 3 is "kl"
	w := tm.wraps()
	if !w[1] || !w[2] || w[3] {
		t.Fatalf("wrap flags before = %v", w)
	}
	tm.WriteString("\x1b[2;1H\x1b[M") // delete row 1: "fghij" moves up with its flag
	if tm.Cell(1, 0).R != 'f' || !w[1] || w[2] || tm.Cell(2, 0).R != 'k' {
		t.Fatalf("after delete line: row1 %q flags %v", tm.Cell(1, 0).R, w)
	}
	tm.WriteString("\x1b[2;1H\x1b[L") // insert a blank row 1: "fghij" moves down with its flag
	if tm.Cell(1, 0).R != ' ' || w[1] || !w[2] || tm.Cell(2, 0).R != 'f' {
		t.Fatalf("after insert line: row1 %q flags %v", tm.Cell(1, 0).R, w)
	}
}

// TestScrollUpScenarios holds the rotation to the copying oracle on the cases
// the damage contract singles out: scrolled rows equal to those they replace,
// a partial region, a view scrolled back, a selection, and vacated rows that
// were blank or not. Version, Epoch, the selection and the view are compared
// along with cells, damage and history.
func TestScrollUpScenarios(t *testing.T) {
	setups := map[string]string{
		"equal rows":      "\x1b[H" + "same\r\nsame\r\nsame\r\nsame\r\nsame\r\nsame",
		"blank below":     "\x1b[Htop\r\nmid\r\nmid\r\n\r\n\r\n\r\n",
		"blank above":     "\x1b[H\r\n\r\n\r\nx\r\ny\r\nz",
		"all blank":       "\x1b[H\x1b[2J",
		"styled":          "\x1b[H\x1b[41mA\r\n\x1b[42mB\r\n\x1b[0mC\r\nD\r\nE\r\nF",
		"history + moves": "1\r\n2\r\n3\r\n4\r\n5\r\n6\r\n7\r\n8\r\n9\r\n",
	}
	type scroll struct{ top, bot, n int }
	scrolls := []scroll{{0, 5, 1}, {1, 2, 1}, {1, 2, 2}, {1, 2, 5}, {1, 5, 2}, {0, 5, 6}, {2, 2, 1}, {0, 3, 3}}
	for name, setup := range setups {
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
					}
					a.scrollUp(sc.top, sc.bot, sc.n)
					b.refScrollUp(sc.top, sc.bot, sc.n)
					if sa, sb := stateOf(a), stateOf(b); !reflect.DeepEqual(sa, sb) {
						t.Fatalf("%s back=%d sel=%v scrollUp%+v: differ in %s", name, back, sel, sc, sa.differs(sb))
					}
				}
			}
		}
	}
}

// TestScrollUpKeepsEveryRowItsOwn scrolls repeatedly in a partial region while
// the view is scrolled back, a copy of the history is held, and checks the
// rows never alias and the history lines never change.
func TestScrollUpKeepsEveryRowItsOwn(t *testing.T) {
	tm := New(8, 6)
	tm.SetScrollbackLimit(30)
	for i := 0; i < 12; i++ {
		tm.WriteString(fmt.Sprintf("line%02d\r\n", i))
	}
	tm.ScrollView(3)
	var held [][]Cell
	for i := 0; i < tm.ScrollbackLen(); i++ {
		held = append(held, append([]Cell(nil), tm.ScrollbackLine(i)...))
	}
	n := tm.ScrollbackLen()
	for i := 0; i < 40; i++ {
		tm.scrollUp(1, 2, 1+i%2)
		tm.WriteString("\x1b[2;1Hnew\x1b[3;1Hmore")
		seen := map[*Cell]bool{}
		for _, p := range rowStorage(tm) {
			if seen[p] {
				t.Fatalf("scroll %d: a row backs two places", i)
			}
			seen[p] = true
		}
	}
	if tm.ScrollbackLen() != n {
		t.Fatalf("a region scroll fed history: %d -> %d lines", n, tm.ScrollbackLen())
	}
	for i, want := range held {
		if !reflect.DeepEqual(tm.ScrollbackLine(i), want) {
			t.Fatalf("history line %d changed", i)
		}
	}
}
