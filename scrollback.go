package vt

// Scrollback: the lines that scrolled off the top of the main screen.
//
// The model follows ghostty's PageList (src/terminal/PageList.zig): history
// is a bounded list of rows that lies above the active screen; the oldest
// rows are pruned when the bound is reached, the alternate screen keeps none,
// and each row records whether it WRAPS onto the next one, which is what lets
// a resize reflow a long line to the new width. ghostty bounds its history in
// bytes of pages; here the bound is a number of lines (SetScrollbackLimit)
// AND a total number of cells, so that neither many short lines nor a few very
// wide ones can grow without limit. Trailing blank cells of a row that does not
// wrap are not stored.

// Scrollback limits.
const (
	// DefaultScrollback is the number of history lines a new Term keeps.
	DefaultScrollback = 10000
	// MaxScrollback is the largest limit SetScrollbackLimit accepts.
	MaxScrollback = 1000000
)

// scrollbackCells is the most cells (16 bytes each) all history rows may hold:
// 256 MiB. A variable so that a test can lower it.
var scrollbackCells = 16 << 20

// spacerHead is Cell.Wide of the blank cell that ends a row when a wide
// character did not fit and went to the next one. A reflow drops it.
const spacerHead = 3

type sbLine struct {
	cells   []Cell
	wrapped bool
}

type scrollback struct {
	lines   []sbLine // a ring
	head, n int
	cells   int
	limit   int
	evicted uint64 // lines dropped from the top, ever
}

func (s *scrollback) at(i int) *sbLine { return &s.lines[(s.head+i)%len(s.lines)] }

// drop removes the oldest line and returns its cell storage, for reuse.
func (s *scrollback) drop() []Cell {
	l := s.at(0)
	buf := l.cells[:0]
	s.cells -= len(l.cells)
	*l = sbLine{}
	s.head = (s.head + 1) % len(s.lines)
	s.n--
	s.evicted++
	return buf
}

func (s *scrollback) push(row []Cell, wrapped bool) {
	if s.limit == 0 {
		// no history to take it: the line leaves the numbering at once, before
		// its trailing blanks are measured for a copy that is never made
		s.evicted++
		for s.n > 0 {
			s.drop()
		}
		return
	}
	end := len(row)
	if !wrapped {
		for end > 0 && blankCell(row[end-1]) {
			end--
		}
	}
	var buf []Cell
	for s.n > 0 && (s.n >= s.limit || s.cells+end > scrollbackCells) {
		if b := s.drop(); buf == nil {
			buf = b
		}
	}
	if s.n == len(s.lines) {
		grown := make([]sbLine, max(16, 2*len(s.lines)))
		for i := 0; i < s.n; i++ {
			grown[i] = *s.at(i)
		}
		s.lines, s.head = grown, 0
	}
	*s.at(s.n) = sbLine{append(buf, row[:end]...), wrapped}
	s.n++
	s.cells += end
}

// truncate drops the m newest lines.
func (s *scrollback) truncate(m int) {
	for ; m > 0; m-- {
		l := s.at(s.n - 1)
		s.cells -= len(l.cells)
		*l = sbLine{}
		s.n--
	}
}

func (s *scrollback) clear() {
	s.evicted += uint64(s.n)
	s.lines, s.head, s.n, s.cells = nil, 0, 0, 0
}

// SetScrollbackLimit sets the most history lines kept, 0..MaxScrollback (a
// value outside is clamped); 0 keeps none. Lines above the new limit are
// dropped, the oldest first.
func (t *Term) SetScrollbackLimit(n int) {
	t.sb.limit = max(0, min(n, MaxScrollback))
	for t.sb.n > t.sb.limit {
		t.sb.drop()
	}
	t.viewOff = min(t.viewOff, t.sb.n)
	t.markAll()
}

// ScrollbackLimit is the most history lines kept.
func (t *Term) ScrollbackLimit() int { return t.sb.limit }

// ScrollbackLen is the number of history lines.
func (t *Term) ScrollbackLen() int { return t.sb.n }

// ScrollbackLine is history line i, 0 the oldest, as stored: its trailing
// blank cells are missing and it must not be modified. It is nil outside
// 0..ScrollbackLen()-1.
func (t *Term) ScrollbackLine(i int) []Cell {
	if i < 0 || i >= t.sb.n {
		return nil
	}
	return t.sb.at(i).cells
}

// ClearScrollback drops all history (what ED 3, CSI 3 J, asks for).
func (t *Term) ClearScrollback() {
	t.sb.clear()
	t.viewOff = 0
	t.markAll()
}

// pushScrollback moves the n top rows of the main screen into history, as the
// screen scrolls them out.
func (t *Term) pushScrollback(n int) {
	for y := 0; y < n; y++ {
		t.sb.push(t.g[y], t.wrapMain[y])
	}
	if t.viewOff > 0 {
		// a scrolled view stays on the same lines
		t.viewOff = min(t.viewOff+n, t.sb.n)
		// The view now shows other lines: a top-anchored region that is not the
		// whole screen moves no row of its own (a blank one scrolls into blank),
		// so nothing else would report it. A whole-screen scroll is reported by
		// scrolled.
		if t.bot < t.rows-1 {
			t.markAll()
		}
	}
}

// ViewOffset is how many lines above the live screen the view is scrolled; 0
// is the live screen, and it is always 0 on the alternate screen.
func (t *Term) ViewOffset() int {
	if t.useAlt {
		return 0
	}
	return t.viewOff
}

// ScrollView scrolls the view n lines back into history (n < 0 forward, toward
// the live screen) and returns the new offset, clamped to 0..ScrollbackLen().
func (t *Term) ScrollView(n int) int {
	if t.useAlt {
		return 0
	}
	old := t.viewOff
	n = max(-t.sb.n, min(n, t.sb.n)) // keeps the sum below from overflowing
	t.viewOff = max(0, min(t.sb.n, t.viewOff+n))
	if t.viewOff != old {
		t.markAll()
	}
	return t.viewOff
}

// viewRow is row y of the view: a history line (shorter than Cols when its
// blanks were not stored) or a row of the live screen.
func (t *Term) viewRow(y int) []Cell {
	v := t.sb.n - t.ViewOffset() + y
	if v < t.sb.n {
		return t.sb.at(v).cells
	}
	return t.g[v-t.sb.n]
}

// ViewCell is the cell at row y, column x of the view, which shows history
// when ViewOffset is above 0; the blank cell outside it.
func (t *Term) ViewCell(y, x int) Cell {
	if y < 0 || y >= t.rows || x < 0 || x >= t.cols {
		return Cell{R: ' '}
	}
	row := t.viewRow(y)
	if x >= len(row) {
		return Cell{R: ' '}
	}
	return row[x]
}

// ViewRuns is Runs for the view.
func (t *Term) ViewRuns(y int) []Run {
	if y < 0 || y >= t.rows {
		return nil
	}
	return runsOf(t.viewRow(y))
}

func rowBlank(row []Cell) bool {
	for _, c := range row {
		if !blankCell(c) {
			return false
		}
	}
	return true
}

// rewrap lays the cells of one logical line out in rows of cols cells. It also
// returns where the cell off (-1: none; len(cells) or more: past the end) went.
// A wide character never splits: one that does not fit at the end of a row goes
// to the next, a spacer head fills the gap.
func rewrap(cells []Cell, cols, off int) (rows [][]Cell, wrapped []bool, curRow, curCol int) {
	var row []Cell
	flush := func(w bool) {
		rows, wrapped = append(rows, row), append(wrapped, w)
		row = nil
	}
	found := off < 0
	for i := 0; i < len(cells); {
		c, used := cells[i], 1
		if c.Wide == spacerHead {
			if !found && off == i {
				found, curRow, curCol = true, len(rows), len(row)
			}
			i++
			continue
		}
		if c.Wide == 1 && i+1 < len(cells) {
			used = 2
		}
		w := used
		if c.Wide == 2 || c.Wide == 1 && (used == 1 || cols < 2) {
			// a tail without its head, a head without its tail, or no room for two
			c, w = Cell{R: ' ', BG: c.BG}, 1
		}
		if len(row)+w > cols {
			if w == 2 && len(row) == cols-1 {
				row = append(row, Cell{R: ' ', Wide: spacerHead})
			}
			flush(true)
		}
		if !found && off < i+used {
			found, curRow, curCol = true, len(rows), len(row)+off-i
		}
		row = append(row, c)
		if w == 2 {
			row = append(row, cells[i+1])
		}
		i += used
	}
	if !found {
		curRow, curCol = len(rows), len(row)+off-len(cells)
	}
	flush(false)
	return rows, wrapped, curRow, curCol
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

// reflowMain re-lays the main screen and its history out for a screen of
// cols by rows, the way ghostty's PageList.resize does: logical lines (rows
// joined by their wrap flags) are wrapped to the new width, the cursor stays on
// the same character, rows pushed off the top go to history, and a screen whose
// cursor is on the bottom row grows by pulling history back. The terminal's
// current size is still the old one.
func (t *Term) reflowMain(cols, rows int) {
	if cols != t.cols || !t.reflow(cols, rows, true) {
		t.reflow(cols, rows, false)
	}
}

// reflow is reflowMain; with fast, and the width unchanged, only the newest
// history is laid out again. It returns false, having changed nothing, when
// that window is too short to fill a grown screen.
func (t *Term) reflow(cols, rows int, fast bool) bool {
	cx, cy, cwrap := t.x, t.y, t.wrap
	if t.useAlt {
		// modes 47 and 1047 do not save the cursor: the saved one may be stale
		cx, cy, cwrap = t.savedMain.x, t.savedMain.y, t.savedMain.wrap
		cx, cy = max(0, min(cx, t.cols-1)), max(0, min(cy, t.rows-1))
	}
	last := cy
	for y := t.rows - 1; y > cy; y-- {
		if t.wrapMain[y] || !rowBlank(t.main[y]) {
			last = y
			break
		}
	}
	var (
		lines      [][]Cell
		cur        []Cell
		curLine    = -1
		curOff     int
		screenLine int
		keep       int // cells the cursor's line must keep: the cursor cell is one
	)
	row := func(r []Cell, wrapped bool) {
		cur = append(cur, r...)
		if !wrapped {
			end := len(cur)
			for end > keep && blankCell(cur[end-1]) {
				end--
			}
			lines, cur, keep = append(lines, cur[:end]), nil, 0
		}
	}
	// With the width unchanged only the newest history can change: the rows a
	// grown screen pulls back, and the line the first screen row continues.
	m := t.sb.n
	if fast {
		m = min(m, rows)
		for m < t.sb.n && t.sb.at(t.sb.n-m-1).wrapped {
			m++
		}
	}
	for i := t.sb.n - m; i < t.sb.n; i++ {
		l := t.sb.at(i)
		row(l.cells, l.wrapped)
	}
	screenLine = len(lines)
	for y := 0; y <= last; y++ {
		if y == cy {
			curLine, curOff = len(lines), len(cur)+cx+btoi(cwrap)
			if rowBlank(t.main[y]) {
				// an empty row continuing a wrapped one: the cursor is on it, not
				// at the end of the row above
				keep = len(cur) + cx + 1
			}
		}
		row(t.main[y], t.wrapMain[y])
	}
	if cur != nil {
		lines = append(lines, cur)
	}

	var (
		all               [][]Cell
		wr                []bool
		s0, curRow, curCl int
	)
	for li, line := range lines {
		off := -1
		if li == curLine {
			off = curOff
		}
		if li == screenLine {
			s0 = len(all)
		}
		r, w, cr, cc := rewrap(line, cols, off)
		if li == curLine {
			curRow, curCl = len(all)+cr, cc
		}
		all, wr = append(all, r...), append(wr, w...)
	}
	n := len(all)
	start := s0
	if n-s0 > rows || cy == t.rows-1 {
		start = max(0, n-rows)
	}
	start = min(start, curRow)
	if m < t.sb.n && start == 0 && n < rows {
		return false // blank rows collapsed: older history may still fill the screen
	}

	t.sb.truncate(m)
	for i := 0; i < start; i++ {
		t.sb.push(all[i], wr[i])
	}
	t.viewOff = min(t.viewOff, t.sb.n)
	g, gw := t.grid(cols, rows), make([]bool, rows)
	for y := 0; y < rows && start+y < n; y++ {
		copy(g[y], all[start+y])
		gw[y] = wr[start+y]
	}
	t.main, t.wrapMain = g, gw
	nx, ny, nwrap := curCl, curRow-start, false
	if nx >= cols {
		// just after a full row is the pending-wrap state; beyond it, the end
		nx, nwrap = cols-1, nx == cols
	}
	if t.useAlt {
		t.savedMain.x, t.savedMain.y, t.savedMain.wrap = nx, ny, nwrap
	} else {
		t.g = g
		t.x, t.y, t.wrap = nx, ny, nwrap
	}
	return true
}
