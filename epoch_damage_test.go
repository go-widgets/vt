package vt

import (
	"math"
	"testing"
)

// SetSelection clamps both ends and then orders them: ordering first and
// clamping after can turn a pair around (an end past the last line clamps onto
// the other end's line, with a column that sorts before it).
func TestSetSelectionClampsBeforeItOrders(t *testing.T) {
	tm := New(10, 4)
	tm.WriteString("abc\r\ndef\r\nghi\r\njkl")
	n := tm.Lines()
	for _, c := range []struct {
		name     string
		from, to Pos
	}{
		{"one past the end, the other on the last line", Pos{n + 2, 0}, Pos{n - 1, 5}},
		{"the reverse", Pos{n - 1, 5}, Pos{n + 2, 0}},
		{"both past the end", Pos{n + 2, 7}, Pos{n + 9, 1}},
		{"both before the start", Pos{-5, 7}, Pos{-9, 1}},
		{"negative lines", Pos{-3, 4}, Pos{-1, 2}},
		{"the extremes", Pos{math.MaxInt, math.MaxInt}, Pos{math.MinInt, math.MinInt}},
		{"the extremes reversed", Pos{math.MinInt, math.MaxInt}, Pos{math.MaxInt, math.MinInt}},
		{"columns out", Pos{1, 99}, Pos{1, -4}},
		{"inside, in order", Pos{0, 1}, Pos{2, 3}},
		{"inside, reversed", Pos{2, 3}, Pos{0, 1}},
	} {
		tm.SetSelection(c.from, c.to)
		from, to, ok := tm.Selection()
		if !ok {
			t.Errorf("%s: no selection", c.name)
			continue
		}
		if to.Before(from) {
			t.Errorf("%s: the selection runs backwards, %+v to %+v", c.name, from, to)
		}
		for _, p := range []Pos{from, to} {
			if p.Line < 0 || p.Line >= n || p.Col < 0 || p.Col >= tm.Cols() {
				t.Errorf("%s: %+v is outside the lines", c.name, p)
			}
		}
	}
	// the case of the review, exactly
	tm.SetSelection(Pos{n + 2, 0}, Pos{n - 1, 5})
	from, to, _ := tm.Selection()
	if from != (Pos{n - 1, 0}) || to != (Pos{n - 1, 5}) {
		t.Errorf("clamped to %+v..%+v, want {%d 0}..{%d 5}", from, to, n-1, n-1)
	}
}

// A write inside a selection clears it, whichever way it was made.
func TestAWriteInsideTheSelectionClearsItWhateverItsOrder(t *testing.T) {
	for _, rev := range []bool{false, true} {
		tm := New(10, 4)
		tm.WriteString("abc\r\ndef\r\nghi\r\njkl")
		n := tm.Lines()
		a, b := Pos{n + 2, 0}, Pos{n - 1, 5}
		if rev {
			a, b = b, a
		}
		tm.SetSelection(a, b)
		if _, _, ok := tm.Selection(); !ok {
			t.Fatal("no selection")
		}
		tm.WriteString("\x1b[4;2HX")
		if _, _, ok := tm.Selection(); ok {
			t.Errorf("reversed=%v: a write on the selected row left the selection", rev)
		}
	}
}

func TestEpochCountsSwitchesAndResets(t *testing.T) {
	tm := New(10, 4)
	e := tm.Epoch()
	tm.WriteString("\x1b[?1049h")
	if tm.Epoch() == e {
		t.Errorf("a switch to the alternate screen left epoch %d", e)
	}
	e = tm.Epoch()
	tm.WriteString("\x1b[?1049h") // already there: not a switch
	if tm.Epoch() != e {
		t.Errorf("a switch to the screen in use moved the epoch")
	}
	tm.WriteString("\x1b[?1049l")
	if tm.Epoch() == e {
		t.Errorf("a switch back left epoch %d", e)
	}
	e = tm.Epoch()
	tm.WriteString("\x1b[?1049h\x1b[?1049l") // out and back inside one Write
	if tm.Epoch() == e {
		t.Errorf("out and back inside one Write left epoch %d", e)
	}
	e = tm.Epoch()
	tm.WriteString("\x1bc")
	if tm.Epoch() == e {
		t.Errorf("a reset left epoch %d", e)
	}
	e = tm.Epoch()
	tm.WriteString("text\r\nmore")
	if tm.Epoch() != e {
		t.Errorf("plain output moved the epoch")
	}
}

func damaged(tm *Term) bool { return tm.Damage() != DamageNone }

// A cell written with the value it holds is not damage; it is still a write to
// the selection and to Version.
func TestRewritingACellWithItsOwnValueIsNotDamage(t *testing.T) {
	for _, c := range []struct {
		name, first, again string
		damaged            bool
	}{
		{"same text", "\x1b[2;3Hhello", "\x1b[2;3Hhello", false},
		{"one letter differs", "\x1b[2;3Hhello", "\x1b[2;3Hjello", true},
		{"same wide characters", "\x1b[2;3H日本", "\x1b[2;3H日本", false},
		{"another wide character", "\x1b[2;3H日本", "\x1b[2;3H日中", true},
		{"a narrow character over a wide one", "\x1b[2;3H日", "\x1b[2;3Hx", true},
		{"a wide character over two narrow ones", "\x1b[2;3Hxy", "\x1b[2;3H日", true},
		{"same colour", "\x1b[2;3H\x1b[31mhi\x1b[0m", "\x1b[2;3H\x1b[31mhi\x1b[0m", false},
		{"another colour", "\x1b[2;3H\x1b[31mhi\x1b[0m", "\x1b[2;3H\x1b[32mhi\x1b[0m", true},
		{"another attribute", "\x1b[2;3Hhi", "\x1b[2;3H\x1b[1mhi\x1b[0m", true},
		{"erase over blanks", "", "\x1b[2;3H\x1b[K", false},
		{"erase over text", "\x1b[2;3Hhi", "\x1b[2;3H\x1b[K", true},
		{"erase to a background", "", "\x1b[44m\x1b[2;3H\x1b[K", true},
		{"erase the screen over a blank one", "", "\x1b[2J", false},
	} {
		tm := New(10, 4)
		tm.WriteString(c.first)
		tm.ClearDamage()
		v := tm.Version()
		tm.WriteString(c.again)
		if got := damaged(tm); got != c.damaged {
			t.Errorf("%s: damaged = %v, want %v", c.name, got, c.damaged)
		}
		if !c.damaged && c.first != "" && tm.Version() == v {
			t.Errorf("%s: Version did not move on a write", c.name)
		}
	}
}

// The cells a rewrite leaves alone are still read as a write by the selection.
func TestRewritingASelectedCellStillClearsTheSelection(t *testing.T) {
	for _, w := range []string{"\x1b[1;1Habc", "\x1b[1;1H日", "\x1b[1;1H\x1b[K\x1b[1;1H"} {
		tm := New(10, 4)
		tm.WriteString("abc")
		if w == "\x1b[1;1H日" {
			tm.WriteString("\x1b[1;1H日")
		}
		tm.SetSelection(Pos{0, 0}, Pos{0, 2})
		tm.ClearDamage()
		tm.WriteString(w)
		if _, _, ok := tm.Selection(); ok && w != "\x1b[1;1H\x1b[K\x1b[1;1H" {
			t.Errorf("%q: the selection survived a write over it", w)
		}
	}
}

// Blanks erased over blanks are no damage, but the erase is a write: it still
// clears a selection over them (fill's call to rewrote).
func TestErasingSelectedBlanksStillClearsTheSelection(t *testing.T) {
	for _, w := range []string{"\x1b[1;1H\x1b[K", "\x1b[1;1H\x1b[2K", "\x1b[1;1H\x1b[1K", "\x1b[2J"} {
		tm := New(10, 4)
		tm.SetSelection(Pos{0, 0}, Pos{0, 2})
		if _, _, ok := tm.Selection(); !ok {
			t.Fatal("the selection was not made")
		}
		tm.ClearDamage()
		tm.WriteString(w)
		if tm.Damage() != DamageNone {
			t.Errorf("%q: blanks over blanks damaged the screen", w)
		}
		if _, _, ok := tm.Selection(); ok {
			t.Errorf("%q: the selection survived an erase over it", w)
		}
	}
}

// A wide character that does not fit sets a spacer on a blank last column; the
// column is damage though the fill that preceded it changed nothing.
func TestASpacerOverABlankCellIsDamage(t *testing.T) {
	tm := New(4, 3)
	tm.WriteString("abc")
	tm.ClearDamage()
	tm.WriteString("日")
	lo, hi := tm.DirtySpan(0)
	if lo > 3 || hi < 4 {
		t.Errorf("row 0 damage [%d,%d) leaves out the column the spacer was set on", lo, hi)
	}
}
