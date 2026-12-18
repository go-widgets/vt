package vt

import (
	"fmt"
	"math"
	"strings"
	"testing"
)

// hist is the history lines as text, joined by "|".
func hist(t *Term) string {
	var l []string
	for i := 0; i < t.ScrollbackLen(); i++ {
		var b strings.Builder
		for _, r := range runsOf(t.ScrollbackLine(i)) {
			b.WriteString(r.Text)
		}
		l = append(l, b.String())
	}
	return strings.Join(l, "|")
}

func viewText(t *Term) string {
	var b strings.Builder
	for y := 0; y < t.Rows(); y++ {
		for _, r := range t.ViewRuns(y) {
			b.WriteString(r.Text)
		}
		b.WriteByte('|')
	}
	return b.String()
}

func TestScrollbackPush(t *testing.T) {
	tm := New(5, 2)
	if tm.ScrollbackLimit() != DefaultScrollback || tm.ScrollbackLen() != 0 {
		t.Fatal("a new terminal keeps the default history")
	}
	tm.WriteString("a\r\nb\r\nc\r\nd")
	if hist(tm) != "a|b" || screen(tm) != "c\nd\n" {
		t.Fatalf("hist %q screen %q", hist(tm), screen(tm))
	}
	if len(tm.ScrollbackLine(0)) != 1 {
		t.Fatal("trailing blanks of a row are not stored")
	}
	if tm.ScrollbackLine(-1) != nil || tm.ScrollbackLine(2) != nil {
		t.Fatal("outside the history is nil")
	}
}

func TestScrollbackLimit(t *testing.T) {
	tm := New(5, 2)
	tm.WriteString("a\r\nb\r\nc\r\nd\r\ne")
	tm.SetScrollbackLimit(2)
	if hist(tm) != "b|c" || tm.ScrollbackLimit() != 2 {
		t.Fatalf("a lower limit drops the oldest: %q", hist(tm))
	}
	tm.WriteString("\r\nf")
	if hist(tm) != "c|d" {
		t.Fatalf("at the limit the oldest goes: %q", hist(tm))
	}
	tm.SetScrollbackLimit(0)
	tm.WriteString("\r\ng\r\nh")
	if tm.ScrollbackLen() != 0 {
		t.Fatal("limit 0 keeps nothing")
	}
	tm.SetScrollbackLimit(-5)
	if tm.ScrollbackLimit() != 0 {
		t.Fatal("negative clamps to 0")
	}
	tm.SetScrollbackLimit(math.MaxInt)
	if tm.ScrollbackLimit() != MaxScrollback {
		t.Fatal("huge clamps to MaxScrollback")
	}
}

func TestScrollbackRing(t *testing.T) {
	tm := New(8, 2)
	tm.SetScrollbackLimit(20)
	for i := 0; i < 100; i++ {
		tm.WriteString(fmt.Sprintf("line%02d\r\n", i))
	}
	if tm.ScrollbackLen() != 20 {
		t.Fatalf("len %d", tm.ScrollbackLen())
	}
	got := hist(tm)
	if !strings.HasPrefix(got, "line79|line80|") || !strings.HasSuffix(got, "|line98") {
		t.Fatalf("ring order: %q", got)
	}
}

func TestScrollbackCellBudget(t *testing.T) {
	old := scrollbackCells
	scrollbackCells = 10
	defer func() { scrollbackCells = old }()
	tm := New(5, 1)
	tm.WriteString("aaaaa\r\nbbbbb\r\nccccc\r\nddddd")
	if hist(tm) != "ccccc|ddddd"[:0]+"bbbbb|ccccc" && hist(tm) != "bbbbb|ccccc" {
		t.Fatalf("the cell budget bounds the history: %q", hist(tm))
	}
	if tm.sb.cells > 10 {
		t.Fatalf("cells %d", tm.sb.cells)
	}
}

func TestScrollbackOnlyFromTopOfMainScreen(t *testing.T) {
	tm := New(5, 4)
	tm.WriteString("\x1b[2;4r\x1b[4;1H1\r\n2\r\n3") // region starts below the top
	if tm.ScrollbackLen() != 0 {
		t.Fatalf("a region below the top makes no history: %q", hist(tm))
	}
	tm = New(5, 4)
	tm.WriteString("a\r\nb\r\n\x1b[1;3r\x1b[3;1Hc\r\nd")
	if hist(tm) != "a" {
		t.Fatalf("a region from the top does: %q", hist(tm))
	}
	tm = New(5, 3)
	tm.WriteString("a\r\nb\r\nc\x1b[2S")
	if hist(tm) != "a|b" {
		t.Fatalf("SU pushes the rows it scrolls out: %q", hist(tm))
	}
	tm.WriteString("\x1b[9S")
	if tm.ScrollbackLen() != 5 {
		t.Fatalf("SU pushes at most the region: %d", tm.ScrollbackLen())
	}
	tm = New(5, 3)
	tm.WriteString("a\r\nb\r\nc\x1b[1;1H\x1b[M")
	if tm.ScrollbackLen() != 0 {
		t.Fatal("DL is not scrolling")
	}
	tm.WriteString("\x1b[?1049h1\r\n2\r\n3\r\n4\r\n5")
	if tm.ScrollbackLen() != 0 {
		t.Fatal("the alternate screen keeps no history")
	}
}

func TestEraseScrollback(t *testing.T) {
	tm := New(5, 2)
	tm.WriteString("a\r\nb\r\nc\r\nd")
	tm.ScrollView(1)
	tm.WriteString("\x1b[3J")
	if tm.ScrollbackLen() != 0 || tm.ViewOffset() != 0 || screen(tm) != "c\nd\n" {
		t.Fatalf("CSI 3 J drops history only: %q %q", hist(tm), screen(tm))
	}
	tm.WriteString("\r\ne\r\nf")
	tm.WriteString("\x1bc")
	if tm.ScrollbackLen() != 0 {
		t.Fatal("RIS drops history")
	}
}

func TestView(t *testing.T) {
	tm := New(4, 3)
	for i := 1; i <= 6; i++ {
		tm.WriteString(fmt.Sprintf("%d\r\n", i))
	}
	// history 1 2 3 4, screen 5 6 (blank)
	if tm.ViewOffset() != 0 || viewText(tm) != "5|6||" {
		t.Fatalf("live: %q", viewText(tm))
	}
	tm.TakeDirty()
	if tm.ScrollView(2) != 2 || viewText(tm) != "3|4|5|" {
		t.Fatalf("up 2: %q", viewText(tm))
	}
	if len(tm.TakeDirty()) != 3 {
		t.Fatal("scrolling the view redraws every row")
	}
	if tm.ScrollView(0) != 2 || len(tm.TakeDirty()) != 0 {
		t.Fatal("no move, no redraw")
	}
	if tm.ViewCell(0, 0).R != '3' || tm.ViewCell(2, 0).R != '5' || tm.ViewCell(0, 3).R != ' ' {
		t.Fatal("ViewCell reads history, the screen, and blanks past a short line")
	}
	if tm.ViewCell(-1, 0).R != ' ' || tm.ViewCell(0, 4).R != ' ' || tm.ViewCell(3, 0).R != ' ' || tm.ViewCell(0, -1).R != ' ' {
		t.Fatal("outside the view is blank")
	}
	if tm.ViewRuns(-1) != nil || tm.ViewRuns(3) != nil {
		t.Fatal("outside the view has no runs")
	}
	// output while scrolled back keeps the view on the same lines
	tm.WriteString("7\r\n")
	if tm.ViewOffset() != 3 || viewText(tm) != "3|4|5|" {
		t.Fatalf("pinned: %d %q", tm.ViewOffset(), viewText(tm))
	}
	// dirty live rows redraw the whole scrolled view
	tm.TakeDirty()
	tm.WriteString("z")
	if len(tm.TakeDirty()) != 3 {
		t.Fatal("a live change while scrolled redraws every row")
	}
	if tm.ScrollView(1000) != tm.ScrollbackLen() || tm.ScrollView(math.MinInt) != 0 || tm.ScrollView(math.MaxInt) != tm.ScrollbackLen() {
		t.Fatal("the offset is clamped")
	}
	tm.ScrollView(1)
	tm.SetScrollbackLimit(0)
	if tm.ViewOffset() != 0 {
		t.Fatal("a lower limit clamps the view")
	}
	tm.WriteString("\x1b[?1049h")
	if tm.ScrollView(1) != 0 || tm.ViewOffset() != 0 || viewText(tm) != "|||" {
		t.Fatalf("the alternate screen has no view: %q", viewText(tm))
	}
}

func TestViewAcrossAlternateScreen(t *testing.T) {
	tm := New(4, 2)
	tm.WriteString("a\r\nb\r\nc\r\nd")
	tm.ScrollView(2)
	tm.WriteString("\x1b[?1049h")
	if tm.ViewOffset() != 0 || tm.ScrollView(1) != 0 || tm.ScrollView(-1) != 0 {
		t.Fatal("no view on the alternate screen")
	}
	tm.WriteString("\x1b[?1049l")
	if tm.ViewOffset() != 2 {
		t.Fatalf("the main view is kept behind it: %d", tm.ViewOffset())
	}
}

func TestWrapFlagsOfAlternateScreen(t *testing.T) {
	tm := New(3, 3)
	tm.WriteString("\x1b[?1049h\x1b[Habcdefg")
	if tm.wrapMain[0] || tm.wrapMain[1] || !tm.wrapAlt[0] || !tm.wrapAlt[1] || tm.wrapAlt[2] {
		t.Fatalf("main %v alt %v", tm.wrapMain, tm.wrapAlt)
	}
}

func TestPinnedViewStopsAtHistoryEnd(t *testing.T) {
	tm := New(4, 1)
	tm.SetScrollbackLimit(2)
	tm.WriteString("a\r\nb\r\nc")
	tm.ScrollView(2)
	tm.WriteString("\r\nd\r\ne")
	if tm.ViewOffset() != 2 {
		t.Fatalf("view offset %d beyond the history of %d", tm.ViewOffset(), tm.ScrollbackLen())
	}
}

func TestReflowWrappedLine(t *testing.T) {
	tm := New(5, 3)
	tm.WriteString("abcdefghij")
	if x, y, _ := tm.Cursor(); x != 4 || y != 1 || !tm.wrap {
		t.Fatal("setup")
	}
	tm.Resize(10, 3)
	if screen(tm) != "abcdefghij\n\n\n" {
		t.Fatalf("widen joins the wrapped rows: %q", screen(tm))
	}
	if x, y, _ := tm.Cursor(); x != 9 || y != 0 || !tm.wrap {
		t.Fatalf("cursor after the last character: %d,%d wrap %v", x, y, tm.wrap)
	}
	tm.Resize(3, 3)
	if hist(tm) != "abc" || screen(tm) != "def\nghi\nj\n" {
		t.Fatalf("narrow splits, the top goes to history: %q %q", hist(tm), screen(tm))
	}
	if x, y, _ := tm.Cursor(); x != 1 || y != 2 || tm.wrap {
		t.Fatalf("cursor: %d,%d", x, y)
	}
	tm.Resize(10, 3)
	if hist(tm) != "" || screen(tm) != "abcdefghij\n\n\n" {
		t.Fatalf("history rows rejoin: %q %q", hist(tm), screen(tm))
	}
	if x, y, _ := tm.Cursor(); x != 9 || y != 0 || !tm.wrap {
		t.Fatalf("cursor at the end of a full row is pending wrap: %d,%d %v", x, y, tm.wrap)
	}
}

func TestReflowKeepsCursorCharacter(t *testing.T) {
	tm := New(6, 3)
	tm.WriteString("abcdefgh\x1b[1;2H") // cursor on b, line wrapped after f
	tm.Resize(4, 4)
	if screen(tm) != "abcd\nefgh\n\n\n" {
		t.Fatalf("%q", screen(tm))
	}
	if x, y, _ := tm.Cursor(); x != 1 || y != 0 {
		t.Fatalf("cursor %d,%d", x, y)
	}
	tm.WriteString("\x1b[2;3H") // on g
	tm.Resize(3, 4)
	if x, y, _ := tm.Cursor(); tm.Cell(y, x).R != 'g' {
		t.Fatalf("cursor on %q at %d,%d", tm.Cell(y, x).R, x, y)
	}
}

func TestReflowRows(t *testing.T) {
	tm := New(5, 3)
	tm.WriteString("1\r\n2\r\n3\r\n4\r\n5")
	if hist(tm) != "1|2" {
		t.Fatal("setup")
	}
	tm.Resize(5, 5)
	if hist(tm) != "" || screen(tm) != "1\n2\n3\n4\n5\n" {
		t.Fatalf("growing with the cursor at the bottom pulls history: %q %q", hist(tm), screen(tm))
	}
	if _, y, _ := tm.Cursor(); y != 4 {
		t.Fatalf("cursor row %d", y)
	}
	tm.Resize(5, 2)
	if hist(tm) != "1|2|3" || screen(tm) != "4\n5\n" {
		t.Fatalf("shrinking pushes the top: %q %q", hist(tm), screen(tm))
	}
	if _, y, _ := tm.Cursor(); y != 1 {
		t.Fatalf("cursor row %d", y)
	}
}

func TestReflowCursorNotAtBottomKeepsTop(t *testing.T) {
	tm := New(5, 4)
	tm.WriteString("a\r\nb\r\nc\r\nd\r\ne\x1b[H")
	tm.Resize(5, 6)
	if hist(tm) != "a" || screen(tm) != "b\nc\nd\ne\n\n\n" {
		t.Fatalf("%q %q", hist(tm), screen(tm))
	}
	if x, y, _ := tm.Cursor(); x != 0 || y != 0 {
		t.Fatalf("cursor %d,%d", x, y)
	}
}

func TestReflowCursorAboveContent(t *testing.T) {
	// the cursor is above rows that hold text; shrinking keeps the cursor on screen
	tm := New(5, 4)
	tm.WriteString("a\r\nb\r\nc\r\nd\x1b[H")
	tm.Resize(5, 2)
	if x, y, _ := tm.Cursor(); x != 0 || y != 0 || tm.Cell(0, 0).R != 'a' {
		t.Fatalf("cursor %d,%d on %q", x, y, tm.Cell(0, 0).R)
	}
	if hist(tm) != "" || screen(tm) != "a\nb\n" {
		t.Fatalf("%q %q", hist(tm), screen(tm))
	}
}

func TestReflowDropsTrailingBlankRows(t *testing.T) {
	tm := New(5, 4)
	tm.WriteString("a\r\nb\r\nc\r\nd\r\ne\r\n") // history a b, screen c d e and a blank row
	tm.WriteString("\x1b[3;1H")
	tm.Resize(5, 2)
	// c is at the cursor, d and e below it are kept; nothing is lost
	got := hist(tm) + "#" + screen(tm)
	if !strings.Contains(got, "c") || !strings.Contains(got, "e") {
		t.Fatalf("%q", got)
	}
}

func TestResizeWithStaleSavedCursor(t *testing.T) {
	// ?47h does not save the cursor, so the one saved earlier may be off screen
	tm := New(10, 10)
	tm.WriteString("\x1b[9;9H\x1b7")
	tm.Resize(10, 5)
	tm.WriteString("\x1b[?47h")
	tm.Resize(10, 3)
	tm.Resize(4, 3)
	tm.WriteString("\x1b[?47l")
	if x, y, _ := tm.Cursor(); x < 0 || x >= 4 || y < 0 || y >= 3 {
		t.Fatalf("cursor %d,%d", x, y)
	}
	tm = New(10, 3)
	tm.WriteString("\x1b[?47h")
	tm.savedMain.x, tm.savedMain.y = -3, -3
	tm.Resize(5, 2)
}

func TestHeightResizeKeepsCursorOnItsBlankRow(t *testing.T) {
	// a line of exactly cols characters, the cursor on the empty row after it
	tm := New(4, 4)
	tm.WriteString("abcd\r\n")
	if x, y, _ := tm.Cursor(); x != 0 || y != 1 {
		t.Fatal("setup")
	}
	tm.Resize(4, 6)
	if x, y, _ := tm.Cursor(); x != 0 || y != 1 || tm.wrap {
		t.Fatalf("cursor %d,%d wrap %v", x, y, tm.wrap)
	}
	tm = New(4, 4)
	tm.WriteString("abcd\x1b[2;1H") // wrap flag unset by the move; make a real continuation
	tm.WriteString("\x1b[1;4Hef")   // writes e at col 4 (pending wrap), f on row 2
	tm.WriteString("\x1b[2;1H\x1b[K\x1b[1;1H\x1b[2;1H")
	tm.Resize(4, 6)
	if x, y, _ := tm.Cursor(); x != 0 || y != 1 {
		t.Fatalf("cursor on a blank continuation row: %d,%d", x, y)
	}
	tm = New(4, 3)
	tm.WriteString("abcdefgh\r\n") // wrapped line, cursor below it
	tm.Resize(4, 5)
	if x, y, _ := tm.Cursor(); x != 0 || y != 2 {
		t.Fatalf("cursor %d,%d", x, y)
	}
}

func TestHeightGrowPullsPastCollapsedBlankRows(t *testing.T) {
	// a wrapped chain ending in blank rows collapses when laid out again, so the
	// newest rows alone do not fill the grown screen
	tm := New(4, 1)
	tm.WriteString("1\r\n2\r\n3\r\nabcd        \r\nq")
	tm.Resize(4, 3)
	if screen(tm) != "3\nabcd\nq\n" {
		t.Fatalf("%q", screen(tm))
	}
	if x, y, _ := tm.Cursor(); x != 1 || y != 2 {
		t.Fatalf("cursor %d,%d", x, y)
	}
}

func TestHeightResizeLeavesOlderHistoryAlone(t *testing.T) {
	tm := New(4, 2)
	tm.WriteString("1111222233334444555566667777\r\n") // one wrapped line then a blank row
	tm.WriteString("x\r\ny")
	before := hist(tm)
	tm.Resize(4, 3)
	tm.Resize(4, 2)
	if hist(tm) != before {
		t.Fatalf("%q != %q", hist(tm), before)
	}
}

func TestReflowDanglingWrapFlag(t *testing.T) {
	// the row below a wrapped row was erased: the flag stays, the line just ends
	tm := New(3, 3)
	tm.WriteString("abcdef\x1b[2;1H\x1b[2K\x1b[1;1H")
	tm.Resize(6, 3)
	if screen(tm) != "abc\n\n\n" {
		t.Fatalf("%q", screen(tm))
	}
}

func TestReflowWide(t *testing.T) {
	tm := New(3, 3)
	tm.WriteString("ab世")
	// a wide character that does not fit goes to the next row
	if tm.Cell(0, 2).Wide != spacerHead || !tm.wrapMain[0] || tm.Cell(1, 0).R != '世' {
		t.Fatalf("setup: %+v %v", tm.Cell(0, 2), tm.wrapMain)
	}
	tm.Resize(6, 3)
	if tm.Cell(0, 2).R != '世' || tm.Cell(0, 2).Wide != 1 || tm.Cell(0, 3).Wide != 2 || tm.Cell(1, 0).R != ' ' {
		t.Fatalf("widen joins across the spacer: %q", screen(tm))
	}
	tm.WriteString("cd")
	tm.Resize(3, 4)
	if screen(tm) != "ab\n世c\nd\n\n" {
		t.Fatalf("narrow keeps the wide character whole: %q", screen(tm))
	}
	if tm.Cell(0, 2).Wide != spacerHead {
		t.Fatal("the gap is a spacer head")
	}
}

// TestDeleteCharsUnwrapsSpacerHead: a spacer head exists only at the end of a
// row that continues on the next one. DCH ends that continuation, so the cell
// it shifts left must become an ordinary blank; otherwise reflow drops it from
// the middle of the row and moves what follows one column left.
func TestDeleteCharsUnwrapsSpacerHead(t *testing.T) {
	tm := New(4, 2)
	tm.WriteString("abc日")
	if tm.Cell(0, 3).Wide != spacerHead || !tm.wrapMain[0] {
		t.Fatalf("setup: %+v %v", tm.Cell(0, 3), tm.wrapMain)
	}
	tm.WriteString("\x1b[1;1H\x1b[P")
	for x := 0; x < 4; x++ {
		if tm.Cell(0, x).Wide == spacerHead {
			t.Fatalf("spacer head left at column %d of an unwrapped row", x)
		}
	}
	if tm.Cell(0, 2).R != ' ' || tm.wrapMain[0] {
		t.Fatalf("the shifted cell is a blank and the row ends: %+v %v", tm.Cell(0, 2), tm.wrapMain)
	}
	tm.WriteString("\x1b[1;4HX")
	tm.Resize(5, 2)
	if got := screen(tm); got != "bc X\n日\n" {
		t.Fatalf("reflow keeps X at column 3: %q", got)
	}
}

// TestResizeAltDropsSpacerHead: the alternate screen is cropped, not
// reflowed, and its rows stop continuing, so a spacer head becomes a blank.
func TestResizeAltDropsSpacerHead(t *testing.T) {
	tm := New(4, 2)
	tm.WriteString("\x1b[?1049habc日")
	if tm.Cell(0, 3).Wide != spacerHead || !tm.wrapAlt[0] {
		t.Fatalf("setup: %+v %v", tm.Cell(0, 3), tm.wrapAlt)
	}
	tm.Resize(6, 2)
	if c := tm.Cell(0, 3); c.R != ' ' || c.Wide != 0 || tm.wrapAlt[0] {
		t.Fatalf("a cropped row keeps no spacer head: %+v %v", c, tm.wrapAlt)
	}
}

func TestRewrap(t *testing.T) {
	c := func(s string) []Cell {
		var out []Cell
		for _, r := range s {
			out = append(out, Cell{R: r})
		}
		return out
	}
	txt := func(rows [][]Cell) string {
		var l []string
		for _, r := range rows {
			var b strings.Builder
			for _, c := range runsOf(r) {
				b.WriteString(c.Text)
			}
			l = append(l, b.String())
		}
		return strings.Join(l, "|")
	}
	rows, wr, _, _ := rewrap(nil, 3, -1)
	if len(rows) != 1 || len(rows[0]) != 0 || wr[0] {
		t.Fatal("an empty line is one empty row")
	}
	rows, wr, _, _ = rewrap(c("abcdef"), 3, -1)
	if txt(rows) != "abc|def" || !wr[0] || wr[1] {
		t.Fatalf("a full last row adds no empty row: %q %v", txt(rows), wr)
	}
	// the cursor: in a later row, on the second cell of a wide pair, past the end
	_, _, r, col := rewrap(c("abcdef"), 3, 4)
	if r != 1 || col != 1 {
		t.Fatalf("cursor %d,%d", r, col)
	}
	_, _, r, col = rewrap(c("abc"), 3, 7)
	if r != 0 || col != 7 {
		t.Fatalf("past the end %d,%d", r, col)
	}
	wide := []Cell{{R: 'a'}, {R: '世', Wide: 1}, {R: 0, Wide: 2}, {R: 'b'}}
	_, _, r, col = rewrap(wide, 4, 2)
	if r != 0 || col != 2 {
		t.Fatalf("on a wide tail %d,%d", r, col)
	}
	// a spacer head is dropped; a cursor on it falls to the end of the line
	sp := []Cell{{R: 'a'}, {R: ' ', Wide: spacerHead}}
	rows, _, r, col = rewrap(sp, 4, 1)
	if txt(rows) != "a" || r != 0 || col != 1 {
		t.Fatalf("%q %d,%d", txt(rows), r, col)
	}
	// no room for a wide character at all: it becomes a blank; a tail alone or a
	// head alone, too
	rows, _, _, _ = rewrap(wide, 1, -1)
	if len(rows) != 3 || rows[1][0].R != ' ' || rows[2][0].R != 'b' {
		t.Fatalf("one column: %v", rows)
	}
	rows, _, _, _ = rewrap([]Cell{{R: 0, Wide: 2}, {R: '世', Wide: 1}}, 4, -1)
	if len(rows) != 1 || rows[0][0].R != ' ' || rows[0][1].R != ' ' {
		t.Fatalf("orphans: %v", rows)
	}
}

func TestReflowWithAlternateScreen(t *testing.T) {
	tm := New(5, 3)
	tm.WriteString("abcdefgh\x1b[?1049h\x1b[HALT")
	tm.Resize(10, 3)
	if screen(tm) != "ALT\n\n\n" {
		t.Fatalf("the alternate screen is cropped, not reflowed: %q", screen(tm))
	}
	tm.WriteString("\x1b[?1049l")
	if screen(tm) != "abcdefgh\n\n\n" {
		t.Fatalf("the main screen was reflowed behind it: %q", screen(tm))
	}
	if x, y, _ := tm.Cursor(); x != 8 || y != 0 {
		t.Fatalf("the saved cursor followed: %d,%d", x, y)
	}
}

func TestResizeSameSizeKeepsHistory(t *testing.T) {
	tm := New(5, 2)
	tm.WriteString("a\r\nb\r\nc")
	tm.Resize(5, 2)
	if hist(tm) != "a" {
		t.Fatal("same size changes nothing")
	}
	tm.WriteString("\x1b[?1049h")
	tm.Resize(5, 3)
	if tm.wrap {
		t.Fatal("alternate screen resize clears the pending wrap")
	}
}

func TestWrapFlagsFollowScrolling(t *testing.T) {
	tm := New(3, 3)
	tm.WriteString("abcdefg") // abc def g
	if !tm.wrapMain[0] || !tm.wrapMain[1] || tm.wrapMain[2] {
		t.Fatalf("flags %v", tm.wrapMain)
	}
	tm.WriteString("\x1b[1;1H\x1b[1L") // insert a line at the top: flags move down
	if tm.wrapMain[0] || !tm.wrapMain[1] || !tm.wrapMain[2] {
		t.Fatalf("scrollDown moves the flags: %v", tm.wrapMain)
	}
	tm.WriteString("\x1b[1;1H\x1b[2K") // erased row: no continuation
	tm.WriteString("\x1b[2;2H\x1b[K")
	if tm.wrapMain[1] {
		t.Fatal("erasing to the end of a row clears its flag")
	}
}

func TestScrollbackSurvivesFuzzyResizes(t *testing.T) {
	tm := New(7, 5)
	for i := 0; i < 60; i++ {
		tm.WriteString(fmt.Sprintf("row %d with some \x1b[31mcolour\x1b[0m and 世界 text\r\n", i))
	}
	for _, sz := range [][2]int{{3, 4}, {20, 2}, {1, 1}, {9, 9}, {2, 6}, {80, 24}, {5, 1}, {7, 5}} {
		tm.Resize(sz[0], sz[1])
		x, y, _ := tm.Cursor()
		if x < 0 || x >= sz[0] || y < 0 || y >= sz[1] {
			t.Fatalf("size %v: cursor %d,%d", sz, x, y)
		}
		tm.WriteString("tail\r\n")
	}
}
