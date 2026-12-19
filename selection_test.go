package vt

import (
	"fmt"
	"strings"
	"testing"
)

// holds fails unless the selection is gone or still selects want.
func holds(t *testing.T, tm *Term, want string) {
	t.Helper()
	if _, _, ok := tm.Selection(); ok {
		if got := tm.SelectionText(); got != want {
			t.Fatalf("the selection points at %q, want %q (or none)", got, want)
		}
	}
}

// A scroll inside a top-anchored partial region pushes a line into history and
// moves nothing below the region: at limit 0 Evicted grows, at limit 1000 it
// does not, and in both the status row's Line differs. A host reading Evicted
// alone is wrong; the terminal's own selection never points at another line.
func TestSelectionTopAnchoredRegion(t *testing.T) {
	for _, limit := range []int{0, 1000} {
		t.Run(fmt.Sprint(limit), func(t *testing.T) {
			tm := New(10, 4)
			tm.SetScrollbackLimit(limit)
			tm.WriteString("\x1b[4;1Hz\x1b[1;2r\x1b[1;1H")
			tm.SetSelection(tm.ViewPos(3, 0), tm.ViewPos(3, 0))
			if tm.SelectionText() != "z" {
				t.Fatal("the setup is wrong")
			}
			tm.WriteString("\x1b[2;1H\n")
			holds(t, tm, "z")
			if _, _, ok := tm.Selection(); ok {
				t.Fatal("a selection below a region that pushed history must be cleared")
			}
		})
	}
}

// ED 3 on the alternate screen grows Evicted (the main screen's history goes)
// while the alternate rows stay where they are.
func TestSelectionAltEraseScrollback(t *testing.T) {
	tm := New(10, 4)
	tm.WriteString("1\n2\n3\n4\n5\n6\x1b[?1049h\x1b[3;1Halt")
	tm.SetSelection(Pos{2, 0}, Pos{2, 2})
	ev := tm.Evicted()
	tm.WriteString("\x1b[3J")
	if tm.Evicted() == ev {
		t.Fatal("the setup is wrong: ED 3 evicted nothing")
	}
	if from, _, ok := tm.Selection(); !ok || from.Line != 2 || tm.SelectionText() != "alt" {
		t.Fatalf("the alternate selection moved: %v %q", ok, tm.SelectionText())
	}
}

// On the main screen ED 3 renumbers the live rows: the selection follows them
// and is cleared only when it started in the history that went.
func TestSelectionMainEraseScrollback(t *testing.T) {
	tm := New(10, 3)
	tm.WriteString("h1\r\nh2\r\nh3\r\nh4\r\nlive")
	tm.SetSelection(Pos{tm.ScrollbackLen() + 2, 0}, Pos{tm.ScrollbackLen() + 2, 3})
	tm.WriteString("\x1b[3J")
	if from, _, ok := tm.Selection(); !ok || from.Line != 2 || tm.SelectionText() != "live" {
		t.Fatalf("the selection did not follow its line: %v %v %q", from, ok, tm.SelectionText())
	}
	tm.WriteString("\n\n\n\n")
	tm.SetSelection(Pos{0, 0}, Pos{tm.Lines() - 1, 0})
	tm.ClearScrollback()
	if _, _, ok := tm.Selection(); ok {
		t.Fatal("a selection that started in the cleared history survived")
	}
}

// Scrolling the whole screen into history changes no text: the selection stays
// on it, even through 100 line feeds, and copies the same.
func TestSelectionSurvivesScrolling(t *testing.T) {
	tm := New(10, 3)
	tm.WriteString("a\r\nbcd\r\ne")
	tm.SetSelection(Pos{0, 0}, Pos{2, 0})
	const want = "a\nbcd\ne"
	if tm.SelectionText() != want {
		t.Fatal("the setup is wrong")
	}
	for i := 0; i < 100; i++ {
		tm.WriteString("\n")
	}
	from, _, ok := tm.Selection()
	if !ok || tm.SelectionText() != want || from.Line != 0 {
		t.Fatalf("lost after scrolling: %v %v %q", from, ok, tm.SelectionText())
	}
	tm.WriteString(strings.Repeat("\n", 20))
	tm.SetScrollbackLimit(5) // the start is dropped
	if _, _, ok := tm.Selection(); ok {
		t.Fatal("a selection whose start left the history survived")
	}
}

// With no history the lines scroll away: the live ones keep their text.
func TestSelectionLimitZero(t *testing.T) {
	tm := New(10, 3)
	tm.SetScrollbackLimit(0)
	tm.WriteString("a\r\nb\r\nc")
	tm.SetSelection(Pos{2, 0}, Pos{2, 0})
	tm.WriteString("\n")
	if from, _, ok := tm.Selection(); !ok || from.Line != 1 || tm.SelectionText() != "c" {
		t.Fatalf("%v %v %q", from, ok, tm.SelectionText())
	}
	tm.SetSelection(Pos{0, 0}, Pos{1, 0})
	tm.WriteString("\n")
	if _, _, ok := tm.Selection(); ok {
		t.Fatal("a selection that scrolled off survived")
	}
}

func TestSelectionClearedByWrite(t *testing.T) {
	set := func() *Term {
		tm := New(10, 3)
		tm.WriteString("abcdef\r\nghijkl\r\nmnopqr")
		tm.SetSelection(Pos{0, 2}, Pos{2, 3}) // c .. p
		if tm.SelectionText() != "cdef\nghijkl\nmnop" {
			t.Fatal("the setup is wrong")
		}
		return tm
	}
	for _, c := range []struct {
		name, in string
		cleared  bool
	}{
		{"inside", "\x1b[2;3HX", true},
		{"first line, in", "\x1b[1;3HX", true},
		{"first line, before", "\x1b[1;1HX", false},
		{"last line, after", "\x1b[3;7HX", false},
		{"last line, in", "\x1b[3;4HX", true},
		{"erase line", "\x1b[2K", true},
		{"insert line", "\x1b[2;1H\x1b[L", true},
		{"delete line", "\x1b[1;1H\x1b[M", true},
		{"reverse index", "\x1b[H\x1bM", true},
		{"alt screen", "\x1b[?1049h", true},
		{"alt screen 47", "\x1b[?47h", true},
		{"full reset", "\x1bc", true},
		{"cursor only", "\x1b[2;2H", false},
	} {
		tm := set()
		tm.WriteString(c.in)
		if _, _, ok := tm.Selection(); ok == c.cleared {
			t.Errorf("%s: selection present %v, want %v", c.name, ok, !c.cleared)
		}
		holds(t, tm, "cdef\nghijkl\nmnop")
	}
	// rows outside the selection change under it without clearing it
	tm := New(10, 4)
	tm.WriteString("abc\r\ndef\r\nghi")
	tm.SetSelection(Pos{1, 0}, Pos{1, 2})
	tm.WriteString("\x1b[1;1HX\x1b[3;1HY\x1b[4;1HZ")
	if tm.SelectionText() != "def" {
		t.Errorf("a write outside the selection cleared it: %q", tm.SelectionText())
	}
	tm = set()
	tm.Resize(8, 3)
	if _, _, ok := tm.Selection(); ok {
		t.Error("Resize kept the selection")
	}
	tm = set()
	tm.WriteString("\x1b[?1049h\x1b[2;1Hxy")
	tm.SetSelection(Pos{1, 0}, Pos{1, 1})
	tm.WriteString("\x1b[?1049l")
	if _, _, ok := tm.Selection(); ok {
		t.Error("leaving the alternate screen kept its selection")
	}
}

func TestSelectionAPI(t *testing.T) {
	tm := New(10, 3)
	tm.WriteString("hello")
	if _, _, ok := tm.Selection(); ok || tm.SelectionText() != "" {
		t.Fatal("a new terminal has a selection")
	}
	v := tm.Version()
	tm.ClearSelection()
	if tm.Version() != v {
		t.Fatal("clearing nothing bumped the version")
	}
	tm.SetSelection(Pos{9, 99}, Pos{-3, -4}) // reversed and out of range
	from, to, ok := tm.Selection()
	if !ok || from != (Pos{0, 0}) || to != (Pos{2, 9}) || tm.Version() == v {
		t.Fatalf("%v %v %v", from, to, ok)
	}
	if tm.SelectionText() != tm.Text(from, to) {
		t.Fatal("SelectionText is not Text")
	}
	v = tm.Version()
	tm.ClearSelection()
	if _, _, ok := tm.Selection(); ok || tm.Version() == v {
		t.Fatal("ClearSelection did nothing")
	}
}

// checkSelection asserts the owned-selection contract over a stream: whatever
// is written after a selection is set, the terminal either clears it or still
// copies the text that was selected.
func checkSelection(t *testing.T, tm *Term, data []byte) {
	t.Helper()
	h := len(data) / 2
	tm.Write(data[:h])
	n := len(data)
	a := Pos{int(data[n/3]) % tm.Lines(), int(data[n/5]) % tm.Cols()}
	b := Pos{int(data[n/4]) % tm.Lines(), int(data[n-1]) % tm.Cols()}
	tm.SetSelection(a, b)
	want := tm.SelectionText()
	// the second half, a byte at a time then whole, checking after each write
	step := max(1, (n-h)/8)
	for k, i := 0, h; i < n; k, i = k+1, i+step {
		// both entry points, so each one's own selection handling is seen
		if k%2 == 0 {
			tm.Write(data[i:min(n, i+step)])
		} else {
			tm.WriteString(string(data[i:min(n, i+step)]))
		}
		if _, _, ok := tm.Selection(); ok {
			if got := tm.SelectionText(); got != want {
				t.Fatalf("selection text changed: %q, was %q", got, want)
			}
		}
	}
}

func TestSelectionOracleSeeds(t *testing.T) {
	for _, s := range []string{
		"hello\r\nworld\r\nabc\r\ndef\r\nghi\r\njkl\r\nmno\r\npqr",
		"ab\x1b[2;3rcd\n\n\n\x1b[?1049hxy\x1b[3J\x1b[?1049lzz",
		"日本語日本語日本語\x1b[2J\x1b[H日本語\x1b[3L\x1b[2M",
	} {
		checkSelection(t, New(10, 4), []byte(s+s))
	}
}

// The scroll that keeps every line must not leave the "keep" state on: an edit
// under the selection after it has to clear it.
func TestSelectionKeepEndsWithTheScroll(t *testing.T) {
	tm := New(10, 3)
	tm.WriteString("abc\r\ndef\r\nghi")
	tm.SetSelection(Pos{1, 0}, Pos{1, 2})
	tm.WriteString("\n") // full-screen scroll into history: kept
	if tm.SelectionText() != "def" {
		t.Fatalf("the scroll lost it: %q", tm.SelectionText())
	}
	tm.WriteString("\x1b[1;1HX") // "def" is on row 0 now
	if _, _, ok := tm.Selection(); ok {
		t.Fatal("an edit under the selection after a scroll kept it")
	}
}

// With history, a row's Line is ScrollbackLen+row: the live rows and the
// history rows must not be mixed up.
func TestSelectionWithHistory(t *testing.T) {
	build := func() *Term {
		tm := New(10, 3)
		tm.WriteString("h0\r\nh1\r\nh2\r\nl0\r\nl1\r\nl2")
		if tm.ScrollbackLen() != 3 {
			t.Fatal("the setup is wrong")
		}
		return tm
	}
	tm := build() // a selection on a live row, edited
	tm.SetSelection(Pos{4, 0}, Pos{4, 1})
	tm.WriteString("\x1b[2;1HX")
	if _, _, ok := tm.Selection(); ok {
		t.Error("an edit under a live-row selection kept it")
	}
	tm = build() // a selection in history, an edit on the live row of the same index
	tm.SetSelection(Pos{1, 0}, Pos{1, 1})
	tm.WriteString("\x1b[2;1HX")
	if tm.SelectionText() != "h1" {
		t.Errorf("an edit of a live row cleared a history selection: %q", tm.SelectionText())
	}
}

// A reply is written while a stream is still being read: what Selection says
// then must already be consistent with the lines that left the numbering.
func TestSelectionInReply(t *testing.T) {
	tm := New(10, 3)
	tm.SetScrollbackLimit(0)
	tm.WriteString("a\r\nb\r\nc")
	tm.SetSelection(Pos{0, 0}, Pos{0, 0})
	seen := false
	tm.SetReply(func([]byte) {
		seen = true
		if from, _, ok := tm.Selection(); ok {
			t.Errorf("a selection whose line left the numbering is reported at %v", from)
		}
	})
	tm.Write([]byte("\n\x1b[5n"))
	if !seen {
		t.Fatal("no reply")
	}
}

// A wide character takes two cells: a selection that starts on its tail or ends
// on its head covers it whole, so an edit of the neighbouring cell of it is an
// edit of the selection.
func TestSelectionWideMargin(t *testing.T) {
	set := func(from, to int) *Term {
		tm := New(10, 2)
		tm.WriteString("a日b") // a at 0, the character at 1-2, b at 3
		tm.SetSelection(Pos{0, from}, Pos{0, to})
		return tm
	}
	tm := set(2, 3) // starts on the tail
	tm.WriteString("\x1b[1;2HX")
	if _, _, ok := tm.Selection(); ok {
		t.Error("an edit of the head of a character a selection starts in kept it")
	}
	tm = set(0, 1) // ends on the head
	tm.WriteString("\x1b[1;3HY")
	if _, _, ok := tm.Selection(); ok {
		t.Error("an edit of the tail of a character a selection ends on kept it")
	}
}

// Write([]byte) and WriteString clear a selection alike.
func TestSelectionWriteEntryPoints(t *testing.T) {
	for name, w := range map[string]func(*Term, string){
		"Write":       func(tm *Term, s string) { tm.Write([]byte(s)) },
		"WriteString": func(tm *Term, s string) { tm.WriteString(s) },
	} {
		tm := New(10, 3)
		w(tm, "abc")
		tm.SetSelection(Pos{0, 0}, Pos{0, 2})
		w(tm, "\x1b[1;2HX")
		if _, _, ok := tm.Selection(); ok {
			t.Errorf("%s: an edit under the selection kept it", name)
		}
	}
}

// ED 3 on the alternate screen drops the main screen's history, and each line
// it drops leaves the numbering; with no history it drops nothing.
func TestEvictedAltED3(t *testing.T) {
	tm := New(10, 2)
	tm.WriteString("\x1b[?1049h\x1b[3J")
	if tm.Evicted() != 0 {
		t.Errorf("ED 3 with no history evicted %d", tm.Evicted())
	}
	tm.WriteString("\x1b[?1049l1\r\n2\r\n3")
	if tm.ScrollbackLen() != 1 {
		t.Fatalf("history %d", tm.ScrollbackLen())
	}
	tm.WriteString("\x1b[?1049h\x1b[3J")
	if tm.Evicted() != 1 || tm.ScrollbackLen() != 0 {
		t.Errorf("ED 3 on the alternate screen: evicted %d, history %d", tm.Evicted(), tm.ScrollbackLen())
	}
}
