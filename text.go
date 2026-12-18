package vt

import "unicode/utf8"

// Selection text and the model's version: what a widget needs to copy a
// selection and to skip a frame when nothing changed.

// MaxTextBytes is the most bytes Text returns: 16 MiB. A selection over the
// whole of a full history (MaxScrollback lines, at most scrollbackCells cells
// stored) would otherwise build a string of a few hundred MiB; the text is
// cut at this size, at a character boundary. A variable so that a test can
// lower it.
var MaxTextBytes = 16 << 20

// Pos addresses a cell of the whole history: Line 0 is the oldest scrollback
// line, then come the rows of the live screen; Col is the column. On the
// alternate screen, which keeps no scrollback, Line 0 is the top row.
type Pos struct{ Line, Col int }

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
//     wrap are dropped (those of a wrapped line stay when text follows them);
//   - a wide character is written once: a selection that starts on its second
//     cell takes it whole, a spacer head (the gap a wide character left at the
//     end of a wrapped row) writes nothing.
//
// The cost is that of the cells selected plus one step per line, and the
// result is cut at MaxTextBytes. An empty history position yields "".
func (t *Term) Text(from, to Pos) string {
	if to.Before(from) {
		from, to = to, from
	}
	n := t.Lines()
	from.Line, to.Line = max(0, min(from.Line, n-1)), max(0, min(to.Line, n-1))
	from.Col, to.Col = max(0, min(from.Col, t.cols-1)), max(0, min(to.Col, t.cols-1))
	var out []byte
	pend := 0 // blanks seen since the last character, kept only if more text follows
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
			if blankCell(c) || c.R == 0 {
				pend++
				continue
			}
			for ; pend > 0; pend-- {
				out = append(out, ' ')
			}
			out = utf8.AppendRune(out, c.R)
		}
		if len(out) >= MaxTextBytes {
			return cut(out)
		}
		if !wrapped && i < to.Line {
			pend = 0
			out = append(out, '\n')
		}
	}
	return cut(out)
}

// cut is b as a string of at most MaxTextBytes bytes, ending on a character
// boundary.
func cut(b []byte) string {
	if len(b) <= MaxTextBytes {
		return string(b)
	}
	b = b[:MaxTextBytes]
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
