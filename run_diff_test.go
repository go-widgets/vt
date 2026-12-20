package vt

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"
)

// The printed run settles damage, selection and Version once per run; the
// reference settles them per character (perCell). Both must end in the same
// state after every Write, whatever the input and however it is split.

var runTokens = []string{
	"a", "b", "hello world ", "xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx",
	"日", "日本語", "é", "e\u0301", "\u200b", "😀", "\u00ad", "\x80", "\xc3", "\xe6\x97", "\xff",
	"\r", "\n", "\r\n", "\b", "\t", "\x07",
	"\x1b[H", "\x1b[2;3H", "\x1b[3;1H", "\x1b[5;20H", "\x1b[1;24H", "\x1b[1;23H", "\x1b[4;1H",
	"\x1b[K", "\x1b[1K", "\x1b[2K", "\x1b[J", "\x1b[1J", "\x1b[2J", "\x1b[3J",
	"\x1b[1m", "\x1b[31m", "\x1b[44m", "\x1b[7m", "\x1b[0m",
	"\x1b[4h", "\x1b[4l", "\x1b[?7l", "\x1b[?7h", "\x1b[2;4r", "\x1b[r",
	"\x1b[S", "\x1b[T", "\x1b[@", "\x1b[2@", "\x1b[P", "\x1b[2P", "\x1b[3X", "\x1b[L", "\x1b[M",
	"\x1b[3b", "\x1b[40b", "\x1bM", "\x1bD", "\x1bE", "\x1b(0", "\x1b(B", "lqqk",
	strings.Repeat("0123456789", 7) + "012345678", strings.Repeat("abcdefghij", 8), strings.Repeat("z", 81),
	"日a", "a日", "日日日", "ab日cd", "e\u0301abc", "abc\u0301", "\x1b[1;1Habc日", "\x1b[1;79H日", "\x1b[1;80Hxy",
	"\x1b[?1049h", "\x1b[?1049l", "\x1b[?47h", "\x1b[?47l", "\x1b[?25l", "\x1b[?25h", "\x1bc",
}

func newRunPair(cols, rows int) (a, b *Term) {
	a, b = New(cols, rows), New(cols, rows)
	b.perCell = true
	return a, b
}

func sameState(t *testing.T, where string, a, b *Term) bool {
	t.Helper()
	bad := func(format string, args ...any) bool {
		t.Errorf("%s: %s", where, fmt.Sprintf(format, args...))
		return false
	}
	if a.Damage() != b.Damage() {
		return bad("Damage %v against %v", a.Damage(), b.Damage())
	}
	for y := 0; y < a.rows; y++ {
		a0, a1 := a.DirtySpan(y)
		b0, b1 := b.DirtySpan(y)
		if a0 != b0 || a1 != b1 {
			return bad("row %d span [%d,%d) against [%d,%d)", y, a0, a1, b0, b1)
		}
		for x := 0; x < a.cols; x++ {
			if a.g[y][x] != b.g[y][x] {
				return bad("cell %d,%d %+v against %+v", y, x, a.g[y][x], b.g[y][x])
			}
		}
	}
	if a.Version() != b.Version() {
		return bad("Version %d against %d", a.Version(), b.Version())
	}
	if a.Work() != b.Work() || a.Epoch() != b.Epoch() {
		return bad("Work/Epoch %d/%d against %d/%d", a.Work(), a.Epoch(), b.Work(), b.Epoch())
	}
	if a.x != b.x || a.y != b.y || a.wrap != b.wrap || a.ViewOffset() != b.ViewOffset() {
		return bad("cursor %d,%d wrap %v view %d against %d,%d wrap %v view %d",
			a.x, a.y, a.wrap, a.ViewOffset(), b.x, b.y, b.wrap, b.ViewOffset())
	}
	af, at, aok := a.Selection()
	bf, bt, bok := b.Selection()
	if af != bf || at != bt || aok != bok {
		return bad("selection %v %v %v against %v %v %v", af, at, aok, bf, bt, bok)
	}
	return true
}

// driveRuns plays one random script on both terminals, split at random points,
// with selections, scrolled-back views and cleared damage between the Writes.
func driveRuns(t *testing.T, seed int64, picks []int) bool {
	rng := rand.New(rand.NewSource(seed))
	cols, rows := 8+rng.Intn(20), 3+rng.Intn(6)
	a, b := newRunPair(cols, rows)
	both := func(f func(*Term)) { f(a); f(b) }
	// some history, so a scrolled-back view exists
	both(func(tm *Term) {
		for i := 0; i < rows+4; i++ {
			tm.WriteString(fmt.Sprintf("line %d of the history\r\n", i))
		}
		tm.ClearDamage()
	})
	var in []byte
	for _, p := range picks {
		in = append(in, runTokens[p%len(runTokens)]...)
	}
	for len(in) > 0 {
		n := 1 + rng.Intn(len(in))
		if rng.Intn(3) == 0 {
			n = 1 + rng.Intn(min(len(in), 12))
		}
		chunk := in[:n]
		in = in[n:]
		switch rng.Intn(8) {
		case 0:
			p := Pos{rng.Intn(rows + 4), rng.Intn(cols)}
			q := Pos{rng.Intn(rows + 4), rng.Intn(cols)}
			both(func(tm *Term) { tm.SetSelection(p, q) })
		case 1:
			both(func(tm *Term) { tm.ClearDamage() })
		case 2:
			k := rng.Intn(4)
			both(func(tm *Term) { tm.ScrollView(k) })
		case 3:
			both(func(tm *Term) { tm.ScrollView(-100) })
		}
		a.Write(chunk)
		b.Write(chunk)
		if !sameState(t, fmt.Sprintf("seed %d after %q", seed, chunk), a, b) {
			return false
		}
	}
	return true
}

func TestPrintedRunsSettleLikeOneCallPerCharacter(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	for seed := int64(0); seed < 3000; seed++ {
		picks := make([]int, 1+rng.Intn(40))
		for i := range picks {
			picks[i] = rng.Intn(len(runTokens))
		}
		if !driveRuns(t, seed, picks) {
			return
		}
	}
}

func FuzzPrintedRuns(f *testing.F) {
	f.Add(int64(1), []byte{3, 3, 0, 20, 3})
	f.Add(int64(7), []byte{2, 4, 4, 18, 2, 40, 2})
	f.Add(int64(9), []byte{3, 13, 3, 24, 3, 60, 3, 3})
	f.Fuzz(func(t *testing.T, seed int64, data []byte) {
		if len(data) > 200 {
			data = data[:200]
		}
		picks := make([]int, len(data))
		for i, d := range data {
			picks[i] = int(d)
		}
		driveRuns(t, seed, picks)
	})
}

// A run that ends at the right margin, or is cut by a wrap, still lands.
func TestPrintedRunsAcrossTheMarginAndAWrap(t *testing.T) {
	a, b := newRunPair(10, 3)
	in := "0123456789ABCDE日本語\r\nxy\x1b[1;1Habcdefghij"
	a.WriteString(in)
	b.WriteString(in)
	sameState(t, "margin", a, b)
	if x0, x1 := a.DirtySpan(0); x0 != 0 || x1 != 10 {
		t.Errorf("row 0 span [%d,%d)", x0, x1)
	}
}

// markRows is mark(y, 0, cols) per row, whatever the state: plain, a selection
// across the rows, a view scrolled into history, Full damage already.
func TestMarkRowsIsOneMarkPerRow(t *testing.T) {
	prep := map[string]func(*Term){
		"plain":    func(*Term) {},
		"selected": func(tm *Term) { tm.SetSelection(Pos{Line: 12, Col: 1}, Pos{Line: 14, Col: 5}) },
		"viewed":   func(tm *Term) { tm.ScrollView(2); tm.ClearDamage() }, // scrolled back, not Full
		"full":     func(tm *Term) { tm.markAll() },
		"fullview": func(tm *Term) { tm.ScrollView(2); tm.markAll() },
	}
	for name, f := range prep {
		for _, r := range [][2]int{{0, 1}, {2, 9}, {0, 24}, {5, 5}} {
			a, b := New(80, 24), New(80, 24)
			for i := 0; i < 40; i++ {
				a.WriteString("line\r\n")
				b.WriteString("line\r\n")
			}
			a.ClearDamage()
			b.ClearDamage()
			f(a)
			f(b)
			a.markRows(r[0], r[1])
			for y := r[0]; y < r[1]; y++ {
				b.mark(y, 0, b.cols)
			}
			sameState(t, fmt.Sprintf("%s %v", name, r), a, b)
		}
	}
}

// Shifting nothing damages nothing, even with the view scrolled back: a scroll
// of blank rows by the whole region leaves them as they were.
func TestScrollingABlankScreenAwayDamagesNothing(t *testing.T) {
	tm := New(80, 24)
	for i := 0; i < 40; i++ {
		tm.WriteString("line\r\n")
	}
	tm.WriteString("\x1b[2J")
	tm.ScrollView(2)
	tm.ClearDamage()
	tm.scrollUp(3, 7, 5)
	if damaged(tm) {
		t.Fatal("a region-wide scroll of blank rows damaged the scrolled-back view")
	}
}

// A character on a free cell takes the run path: it is pending, not settled.
func TestAPrintedCharacterJoinsTheRun(t *testing.T) {
	tm := New(80, 24)
	tm.printUnicode('a')
	if tm.runN != 1 {
		t.Fatalf("run of %d after one print, want 1", tm.runN)
	}
	tm.flushRun()
	if tm.runN != 0 || !damaged(tm) {
		t.Fatalf("flushed run of %d, damaged %v", tm.runN, damaged(tm))
	}
}

// feedAll sends printable ASCII at the ground state to asciiRun, and nothing
// else: the two paths settle the same cells, so the bytes it took are the only
// witness of which one ran.
func TestFeedAllSendsPrintableASCIIToTheRunPath(t *testing.T) {
	tm := New(80, 24)
	tm.Write([]byte("hello"))
	if tm.asciiTaken != 5 {
		t.Errorf("5 printable bytes: asciiRun took %d, want 5", tm.asciiTaken)
	}
	tm.Write([]byte("\x1b[1mab")) // an escape sequence is the parser's, the two letters after it the run's
	if tm.asciiTaken != 7 {
		t.Errorf("after an escape sequence and 2 letters: asciiRun took %d in all, want 7", tm.asciiTaken)
	}
	tm.Write([]byte("\xc3a")) // a UTF-8 lead is pending: the letter that breaks it goes to the parser
	if tm.asciiTaken != 7 {
		t.Errorf("a letter after a UTF-8 lead: asciiRun took %d in all, want 7", tm.asciiTaken)
	}
	tm.Write([]byte("\x1b7")) // an escape is open: its operand is not text
	if tm.asciiTaken != 7 {
		t.Errorf("an escape operand: asciiRun took %d in all, want 7", tm.asciiTaken)
	}
}
