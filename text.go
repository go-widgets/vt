package vt

import "unicode/utf8"

// Selection text and the model's version: what a widget needs to copy a
// selection and to skip a frame when nothing changed.

// maxTextBytes is the most bytes Text returns: 16 MiB. A selection over the
// whole of a full history (MaxScrollback lines, at most scrollbackCells cells
// stored) would otherwise build a string of a few hundred MiB; the text is
// cut at this size, at a character boundary. A variable so that a test can
// lower it.
var maxTextBytes = 16 << 20

// Pos addresses a cell of the whole history: Line 0 is the oldest scrollback
// line, then come the rows of the live screen; Col is the column. On the
// alternate screen, which keeps no scrollback, Line 0 is the top row.
//
// A Pos is valid until the lines move: when a line leaves the numbering from
// the top (see Evicted) every Line shifts down by one, and Resize reflows the
// lines and renumbers them, so a host drops its selection on Resize.
type Pos struct{ Line, Col int }

// ViewPos is the Pos of the cell at row, col of the view (what ViewCell shows):
// it honours ViewOffset, so a view scrolled into history maps to history lines,
// and the alternate screen, which has no history, maps row to Line directly. A
// host must use it rather than add ScrollbackLen itself, which is wrong on the
// alternate screen. A row or col outside the view is clamped to it (before any
// arithmetic, so a huge value cannot overflow into another line).
func (t *Term) ViewPos(row, col int) Pos {
	row, col = max(0, min(row, t.rows-1)), max(0, min(col, t.cols-1))
	if t.useAlt {
		return Pos{row, col}
	}
	return Pos{t.sb.n - t.viewOff + row, col}
}

// Evicted counts, since the start, the lines that left the top of the line
// numbering, each one shifting the Pos.Line of every line after it down by one:
// lines dropped by the scrollback limit, by the cell budget, by ClearScrollback
// (or ED 3, or a full reset) and by SetScrollbackLimit, and lines that scroll
// off the top of the main screen when the limit is 0 (there is no history to
// receive them). It only grows. A host that keeps a selection subtracts the
// growth of Evicted from each Pos.Line to keep it on the same text (a line that
// falls below 0 is gone).
//
// Evicted does NOT move when the text at a Pos changes without any Line
// numbering shift: scrolling inside a partial scroll region (DECSTBM that does
// not span the whole screen), anything on the alternate screen (it keeps no
// history, a scroll there rewrites rows in place), and ordinary writes. For
// those the content at a Pos changes under the host, so a host that must not
// copy stale text also compares Version before and after.
func (t *Term) Evicted() uint64 { return t.sb.evicted }

// Before reports whether p comes before q in reading order.
func (p Pos) Before(q Pos) bool {
	return p.Line < q.Line || p.Line == q.Line && p.Col < q.Col
}

// Lines is the number of addressable lines: the scrollback plus the rows of
// the live screen, or only the rows on the alternate screen.
func (t *Term) Lines() int {
	if t.useAlt {
		return t.rows
	}
	return t.sb.n + t.rows
}

// lineAt is line i (0 <= i < Lines) and whether it autowraps onto line i+1.
// A history line may be shorter than Cols: its trailing blanks are not stored.
func (t *Term) lineAt(i int) ([]Cell, bool) {
	if !t.useAlt {
		if i < t.sb.n {
			l := t.sb.at(i)
			return l.cells, l.wrapped
		}
		i -= t.sb.n
	}
	return t.g[i], t.wraps()[i]
}

// Text returns the text from one position to the other, both included, in
// either order (a position outside the history is clamped to it, a column
// outside 0..Cols-1 likewise). It is what a selection copies. It follows
// Ghostty's selectionString, which formats with unwrap on and trim on
// (Screen.zig:3117-3136, formatter.zig:1366-1372):
//
//   - a line that autowrap continued on the next one (the wrap flag that
//     reflow keeps) is joined to it with nothing between; any other line end is
//     "\n", with none after the last line;
//   - blank cells become spaces, but the trailing blanks of a line that does not
//     wrap are dropped (those of a wrapped line stay when text follows them),
//     and so are blank lines at the end of the selection: both are held back and
//     written only when text follows (formatter.zig:1300-1368). A cell is blank by
//     its content alone (a space or empty), whatever its background or
//     attributes, as in Ghostty's plain formatter (formatter.zig:1449-1465);
//   - concealed text (SGR 8, Hidden) is copied as blanks, so that a selection
//     never carries what the screen does not show;
//   - a wide character is written once: a selection that starts on its second
//     cell takes it whole, a spacer head (the gap a wide character left at the
//     end of a wrapped row) writes nothing.
//
// The cost is that of the cells selected plus one step per line, and the
// result is cut at 16 MiB (a character boundary); the walk stops at the first
// non-blank cell met once the cap is reached (the blanks before it are only
// counted, never written). An empty history position yields "".
func (t *Term) Text(from, to Pos) string {
	if to.Before(from) {
		from, to = to, from
	}
	n := t.Lines()
	from.Line, to.Line = max(0, min(from.Line, n-1)), max(0, min(to.Line, n-1))
	from.Col, to.Col = max(0, min(from.Col, t.cols-1)), max(0, min(to.Col, t.cols-1))
	var out []byte
	// Blanks and line ends seen since the last character, written only if
	// more text follows.
	pend, pendNL := 0, 0
	for i := from.Line; i <= to.Line; i++ {
		cells, wrapped := t.lineAt(i)
		lo, hi := 0, len(cells)-1
		if i == from.Line {
			lo = from.Col
			if lo > 0 && lo < len(cells) && cells[lo].Wide == 2 {
				lo-- // the head of the character the selection starts in
			}
		}
		if i == to.Line {
			hi = min(hi, to.Col)
		}
		for x := lo; x <= hi; x++ {
			c := cells[x]
			if c.Wide == 2 || c.Wide == spacerHead {
				continue
			}
			if c.R == ' ' || c.R == 0 || c.A&Hidden != 0 {
				pend++
				if c.Wide == 1 {
					pend++ // a concealed wide character still takes two columns
				}
				continue
			}
			for ; pendNL > 0 && len(out) < maxTextBytes; pendNL-- {
				out = append(out, '\n')
			}
			for ; pend > 0 && len(out) < maxTextBytes; pend-- {
				out = append(out, ' ')
			}
			if len(out) >= maxTextBytes {
				return cut(out) // the flush filled it: the rest is not read
			}
			out = utf8.AppendRune(out, c.R)
		}
		if !wrapped && i < to.Line {
			pend = 0
			pendNL++
		}
	}
	return cut(out)
}

// cut is b as a string of at most maxTextBytes bytes, ending on a character
// boundary.
func cut(b []byte) string {
	if len(b) <= maxTextBytes {
		return string(b)
	}
	b = b[:maxTextBytes]
	for len(b) > 0 && !utf8.Valid(b) {
		b = b[:len(b)-1]
	}
	return string(b)
}

// Version changes every time Write, WriteString, Resize, ScrollView,
// ClearScrollback or SetScrollbackLimit changes what the model shows: a cell,
// the cursor, its visibility, the screen in use, the view's offset or the
// history. A host that finds the version it drew last redraws nothing. It
// starts above 0 and only grows; a change may bump it more than once, and a
// stream that rewrites a cell with its own value may bump it though nothing
// differs.
func (t *Term) Version() uint64 { return t.ver }

// look is what a Write can change without damaging a cell: the cursor and the
// recorded modes (a cell, the screen in use and the history all go through
// mark or markAll, which bump the version themselves).
type look struct {
	x, y  int
	on    bool
	modes Mode
}

func (t *Term) look() look { return look{t.x, t.y, t.cursorOn, t.modes} }

// SetNewlineMode sets the new line mode: a line feed (LF, VT, FF) also returns
// the carriage, as ANSI mode 20 (LNM, CSI 20 h) does and as xterm.js's
// convertEol does. The sequences CSI 20 h and CSI 20 l set the same flag, and a
// full reset (ESC c) clears it. Ghostty's linefeed does the same
// (Terminal.zig:2533-2536, mode "linefeed" = ANSI 20, modes.zig:372); IND
// (ESC D) is not a line feed and never returns the carriage.
func (t *Term) SetNewlineMode(on bool) {
	if t.lnm != on {
		t.lnm = on
		t.ver++
	}
}

// NewlineMode reports whether new line mode is on.
func (t *Term) NewlineMode() bool { return t.lnm }
