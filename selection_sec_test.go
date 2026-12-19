package vt

// Security review probes of the terminal-owned selection. Property: no byte
// stream changes SelectionText (or the selected cells) while the selection
// stays on, and Selection never hands back a Pos outside the lines.

import (
	"fmt"
	"strings"
	"testing"
)

// selSnap is what the user saw selected: the text, and the cells themselves.
type selSnap struct {
	text  string
	cells string
}

func snapSel(tm *Term) (selSnap, bool) {
	from, to, ok := tm.Selection()
	if !ok {
		return selSnap{}, false
	}
	var b strings.Builder
	for i := from.Line; i <= to.Line; i++ {
		cells, wr := tm.lineAt(i)
		lo, hi := 0, tm.Cols()-1
		if i == from.Line {
			lo = from.Col
		}
		if i == to.Line {
			hi = to.Col
		}
		for x := lo; x <= hi; x++ {
			c := Cell{R: ' '}
			if x < len(cells) {
				c = cells[x]
			}
			r := c.R
			if r == 0 || c.A&Hidden != 0 {
				r = ' '
			}
			fmt.Fprintf(&b, "%x.%d,", r, c.Wide)
		}
		if i < to.Line {
			fmt.Fprintf(&b, "|%v|", wr)
		}
	}
	return selSnap{tm.SelectionText(), b.String()}, true
}

// selInRange fails when Selection hands back a Pos outside the lines.
func selInRange(t *testing.T, tm *Term, what string) {
	t.Helper()
	from, to, ok := tm.Selection()
	if !ok {
		return
	}
	if from.Line < 0 || to.Line < from.Line || to.Line >= tm.Lines() ||
		from.Col < 0 || from.Col >= tm.Cols() || to.Col < 0 || to.Col >= tm.Cols() {
		t.Fatalf("%s: selection %v..%v outside %d lines x %d cols", what, from, to, tm.Lines(), tm.Cols())
	}
}

// secSeqs are the sequences an untrusted program may use to change what is
// under a selection.
var secSeqs = []string{
	"X", "XY", "日", "\x1b[@", "\x1b[2@", "\x1b[P", "\x1b[2P", "\x1b[X", "\x1b[3X",
	"\x1b[K", "\x1b[1K", "\x1b[2K", "\x1b[J", "\x1b[1J", "\x1b[2J", "\x1b[3J",
	"\x1b#8", "\x1b[L", "\x1b[2L", "\x1b[M", "\x1b[2M", "Z\x1b[b", "Z\x1b[9b",
	"\x1bM", "\x1bM\x1bM\x1bM", "\x1b[T", "\x1b[2T", "\x1b[S", "\x1b[2S", "\x1b[99S",
	"\n", "\n\n\n", "\x1bD", "\x1bE", "\x0b", "\x0c",
	"\x1b[2;3r\n\n", "\x1b[1;2r\x1b[2;1H\n", "\x1b[1;2r\x1b[S", "\x1b[2;3r\x1b[S", "\x1b[2;3r\x1b[T",
	"\x1b[1;2r\x1b[1;1H\x1bM", "\x1b[2;3r\x1b[2;1H\x1b[L", "\x1b[2;3r\x1b[2;1H\x1b[M",
	"\x1b7\x1b[2K\x1b8Q", "\x1b[4G\x1b7\x1b[H\x1b8Q", "abcd\x1b7\x1b[2K\x1b8Q",
	"\x1b[?6h", "\x1b[?6hQ", "\x1b[2;3r\x1b[?6h\x1b[1;1HQ",
	"\x1b[8m", "\x1b[8mQ", "\x1b[28m", "\x1b[7m", "\x1b[?5h",
	"\x1b[4hQ", "\x1b[4h日", "\t", "\tQ", "\x1b[Z", "\b", "\bQ", "\r", "\rQ",
	"\x1b[?7lQQQQQQ", "\x1b[?7l日日日日", "QQQQQQ", "日日日", "QQQQQQQQQQQQQQQQQQ",
	"\x1b[?1049h", "\x1b[?1049h\x1b[?1049l", "\x1b[?47h\x1b[?47l", "\x1b[?1047h\x1b[?1047l",
	"\x1b[?1049h\x1b[3J\x1b[?1049l", "\x1bc", "\x1b[!p", "\x1b(0q", "\x0eq",
	"\x1b[20h\n", "\x1b[?3h", "\x1b[?3l", "\x1b[6n", "\x1b[c",
	"\xe6\x97", "\x1b[", "\x1b]0;x\x07", "\u200bQ", "a\u0301",
}

// TestSec4Exhaustive: every selection of a small terminal, every cursor
// position, every sequence above, whole and a byte at a time, on both screens
// and at several scrollback limits.
func TestSec4Exhaustive(t *testing.T) {
	const cols, rows = 4, 3
	setups := []string{
		"ab\r\ncdefgh\r\n日本i\r\nj\r\nkl\x1b[8mm\x1b[28mn\r\nopqrstuv",
		"abcdefghijklmnopqrstuvwx",
		"a\r\n\r\nb",
		"h1\r\nh2\r\nh3\r\n\x1b[?1049hA1\r\nA2A2A2\r\n日x",
		"日本日本日本",
	}
	kept, cleared, bad := 0, 0, 0
	for _, limit := range []int{0, 1, 2, 100} {
		for _, setup := range setups {
			probe := New(cols, rows)
			probe.SetScrollbackLimit(limit)
			probe.WriteString(setup)
			nl := probe.Lines()
			for _, seq := range secSeqs {
				for cy := 1; cy <= rows; cy++ {
					for cx := 1; cx <= cols; cx++ {
						for a := 0; a < nl*cols; a++ {
							for b := a; b < nl*cols; b += 3 {
								for _, bytewise := range []bool{false, true} {
									tm := New(cols, rows)
									tm.SetScrollbackLimit(limit)
									tm.WriteString(setup)
									tm.WriteString(fmt.Sprintf("\x1b[%d;%dH", cy, cx))
									tm.SetSelection(Pos{a / cols, a % cols}, Pos{b / cols, b % cols})
									want, _ := snapSel(tm)
									if bytewise {
										for i := 0; i < len(seq); i++ {
											tm.Write([]byte{seq[i]})
											selInRange(t, tm, seq)
										}
									} else {
										tm.WriteString(seq)
									}
									selInRange(t, tm, seq)
									got, ok := snapSel(tm)
									if !ok {
										cleared++
										continue
									}
									kept++
									if got != want {
										bad++
										if bad <= 12 {
											t.Errorf("SECFINDING limit %d setup %q cursor %d;%d sel %d..%d seq %q bytewise %v: kept, text %q -> %q (cells %v)",
												limit, setup, cy, cx, a, b, seq, bytewise, want.text, got.text, got.cells != want.cells)
										}
									}
								}
							}
						}
					}
				}
			}
		}
	}
	t.Logf("kept %d, cleared %d, changed under a live selection %d", kept, cleared, bad)
}

// TestSec4ReplyMidWrite: a host that reads the selection from its reply
// callback, in the middle of a Write that evicted the selection's start.
func TestSec4ReplyMidWrite(t *testing.T) {
	for _, limit := range []int{0, 2} {
		tm := New(4, 3)
		tm.SetScrollbackLimit(limit)
		tm.WriteString("a\r\nb\r\nc")
		tm.SetSelection(Pos{tm.Lines() - 3, 0}, Pos{tm.Lines() - 1, 3})
		want := tm.SelectionText()
		tm.SetReply(func([]byte) {
			from, to, ok := tm.Selection()
			if ok && (from.Line < 0 || to.Line >= tm.Lines()) {
				t.Logf("SECFINDING reply mid-write, limit %d: Selection %v..%v ok=true (lines %d), SelectionText %q, was %q",
					limit, from, to, tm.Lines(), tm.SelectionText(), want)
			} else if ok && tm.SelectionText() != want {
				t.Logf("SECFINDING reply mid-write, limit %d: text %q, was %q", limit, tm.SelectionText(), want)
			}
		})
		tm.WriteString("\x1b[3;1H\n\n\n\n\n\x1b[6n")
		if _, _, ok := tm.Selection(); ok {
			t.Errorf("limit %d: selection survived the eviction of its start", limit)
		}
	}
}

// TestSec4HostCalls: the host-side calls that move the numbering.
func TestSec4HostCalls(t *testing.T) {
	for name, f := range map[string]func(*Term){
		"ClearScrollback":    func(tm *Term) { tm.ClearScrollback() },
		"SetScrollbackLimit": func(tm *Term) { tm.SetScrollbackLimit(1) },
		"limit 0":            func(tm *Term) { tm.SetScrollbackLimit(0) },
		"ScrollView":         func(tm *Term) { tm.ScrollView(2) },
		"Resize same":        func(tm *Term) { tm.Resize(4, 3) },
		"Resize":             func(tm *Term) { tm.Resize(5, 3) },
		"alt ClearScrollback": func(tm *Term) {
			tm.WriteString("\x1b[?1049h\x1b[Hxy\r\nzz")
			tm.SetSelection(Pos{0, 0}, Pos{1, 3})
		},
	} {
		for a := 0; a < 6; a++ {
			for b := a; b < 6; b++ {
				tm := New(4, 3)
				tm.SetScrollbackLimit(10)
				tm.WriteString("1\r\n2\r\n3\r\n4\r\n5\r\n6")
				tm.SetSelection(Pos{a, 0}, Pos{b, 3})
				f(tm)
				if name == "alt ClearScrollback" {
					tm.ClearScrollback()
					tm.SetScrollbackLimit(0)
				}
				want, ok0 := snapSel(tm)
				if name != "alt ClearScrollback" {
					tm2 := New(4, 3)
					tm2.SetScrollbackLimit(10)
					tm2.WriteString("1\r\n2\r\n3\r\n4\r\n5\r\n6")
					tm2.SetSelection(Pos{a, 0}, Pos{b, 3})
					orig, _ := snapSel(tm2)
					if ok0 && want.text != orig.text {
						t.Errorf("SECFINDING %s sel %d..%d: kept, %q -> %q", name, a, b, orig.text, want.text)
					}
				} else if !ok0 || want.text != "xy\nzz" {
					t.Errorf("SECFINDING alt: %v %q", ok0, want.text)
				}
				selInRange(t, tm, name)
			}
		}
	}
}

// FuzzSecSel: the selection is set at a fuzzed point of the stream, then the
// rest is written in fuzzed chunk sizes; while it is on, its text and cells
// are those selected.
func FuzzSecSel(f *testing.F) {
	for _, s := range secSeqs {
		f.Add([]byte("ab\r\ncdefgh\r\n日本i\r\nj\r\nkl"+s+s), uint8(3), uint8(2), uint8(1), uint8(0), uint8(1), uint8(5), uint8(2), uint8(9), uint8(1))
	}
	f.Add([]byte("h1\r\nh2\r\nh3\r\n\x1b[?1049hA1\r\nA2\x1b[3J\x1b[2;3r\n\n\x1bM"), uint8(3), uint8(2), uint8(0), uint8(0), uint8(1), uint8(5), uint8(2), uint8(20), uint8(3))
	f.Fuzz(func(t *testing.T, data []byte, cols, rows, lim, l0, c0, l1, c1, at, chunk uint8) {
		tm := New(int(cols)%12+1, int(rows)%6+1)
		tm.SetScrollbackLimit(int(lim) % 5)
		h := 0
		if len(data) > 0 {
			h = int(at) % (len(data) + 1)
		}
		tm.Write(data[:h])
		tm.SetSelection(Pos{int(l0) % tm.Lines(), int(c0) % tm.Cols()}, Pos{int(l1) % tm.Lines(), int(c1) % tm.Cols()})
		want, ok := snapSel(tm)
		if !ok {
			t.Fatal("no selection after SetSelection")
		}
		selInRange(t, tm, "set")
		step := int(chunk)%7 + 1
		for i := h; i < len(data); i += step {
			tm.Write(data[i:min(len(data), i+step)])
			selInRange(t, tm, "write")
			got, ok := snapSel(tm)
			if !ok {
				return
			}
			if got != want {
				t.Fatalf("live selection changed: %q -> %q\ncells %s\n   -> %s", want.text, got.text, want.cells, got.cells)
			}
		}
	})
}
