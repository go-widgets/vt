package vt

// The terminal owns the selection, as Ghostty's Screen does (Screen.zig:3024-3068
// select stores it in the screen, 3071-3077 clearSelection drops it, 488 reset
// clears it; Terminal.zig:5817 clears it on a screen switch). A host cannot keep
// a selection right from Evicted alone: a scroll inside a top-anchored partial
// region moves the lines below it without evicting any, and ED 3 on the
// alternate screen grows Evicted while its rows stay where they are. Here the
// terminal sees every change, so it keeps the selection on the same text or
// drops it.
//
// Where Ghostty's pins clamp to the top of the history when it is pruned, this
// selection is CLEARED once its start is gone: a clamped selection would copy
// other text than the one that was selected.

// selState is the selection. On the main screen the lines are stored as
// Line+Evicted at the time they were set, so that a line leaving the top of the
// numbering moves them without any bookkeeping; on the alternate screen, which
// has no history, as the row.
type selState struct {
	on     bool
	fl, tl uint64 // first and last line
	fc, tc int    // first and last column, both included
}

// base is what to add to a Line to get its stored form.
func (t *Term) selBase() uint64 {
	if t.useAlt {
		return 0
	}
	return t.sb.evicted
}

// SetSelection selects the text from one Pos to the other, both included, in
// either order; a Pos outside the lines or columns is clamped, as Text does. It
// replaces any selection. The terminal keeps it on the same text while the
// screen scrolls into history, and clears it when its start leaves the history,
// when a cell inside it changes, on a screen switch, on Resize and on a reset.
func (t *Term) SetSelection(from, to Pos) {
	n := t.Lines()
	from.Line, to.Line = max(0, min(from.Line, n-1)), max(0, min(to.Line, n-1))
	from.Col, to.Col = max(0, min(from.Col, t.cols-1)), max(0, min(to.Col, t.cols-1))
	// ordered after the clamp: two Pos past the end are one Pos, and clamping a
	// pair that was ordered against the unclamped values can turn it around
	if to.Before(from) {
		from, to = to, from
	}
	b := t.selBase()
	t.sel = selState{true, uint64(from.Line) + b, uint64(to.Line) + b, from.Col, to.Col}
	t.ver++
}

// ClearSelection drops the selection.
func (t *Term) ClearSelection() {
	if t.sel.on {
		t.sel = selState{}
		t.ver++
	}
}

// Selection is the selected range, first to last, both included, with the
// Lines of now; ok is false when nothing is selected.
func (t *Term) Selection() (from, to Pos, ok bool) {
	b := t.selBase()
	// One home for "its start has left the numbering": checked here, on every
	// read, so that no caller (a reply callback in the middle of a Write, say)
	// can see a Line that wrapped. The dead selection stays stored until the
	// next SetSelection or clear; Evicted only grows, so it never revives.
	if !t.sel.on || t.sel.fl < b {
		return Pos{}, Pos{}, false
	}
	return Pos{int(t.sel.fl - b), t.sel.fc}, Pos{int(t.sel.tl - b), t.sel.tc}, true
}

// SelectionText is the text of the selection (see Text), "" when there is none.
func (t *Term) SelectionText() string {
	from, to, ok := t.Selection()
	if !ok {
		return ""
	}
	return t.Text(from, to)
}

// selTouch clears the selection when the columns x0..x1-1 of row y, about to
// change, may belong to its text. No margin is needed for a wide character:
// every caller widens its span to both halves of each wide character it
// damages (put, fill, splitWide in shiftRight and deleteChars), so damage to
// the head or the tail of one always reaches the column the selection holds.
func (t *Term) selTouch(y, x0, x1 int) {
	if !t.sel.on || t.selKeep {
		return
	}
	line := y
	if !t.useAlt {
		line += t.sb.n
	}
	l := uint64(line) + t.selBase()
	if l < t.sel.fl || l > t.sel.tl {
		return
	}
	if l == t.sel.fl && x1 <= t.sel.fc || l == t.sel.tl && x0 > t.sel.tc {
		return
	}
	t.ClearSelection()
}
