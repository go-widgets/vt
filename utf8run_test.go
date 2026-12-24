package vt

import (
	"math/rand"
	"strings"
	"testing"
	"unicode/utf8"
)

// utf8RunInput is a random stream of well-formed and ill-formed UTF-8 (cut
// sequences, overlongs, surrogates, out-of-range and stray bytes), wide and
// zero-width characters, C1 code points written as UTF-8, controls, and the
// sequences that change how a print lands: cursor moves, SGR, insert mode,
// the DEC graphics set, autowrap and scroll regions.
func utf8RunInput(seed int64, n int) []byte {
	r := rand.New(rand.NewSource(seed))
	runes := []rune{'a', 'Z', 0xe9, 0xa0, 0x85, 0x9f, 0x301, 0x200d, 0xfe0f, 0x3b1, 0x416,
		0x4e2d, 0xac00, 0xff21, 0x1f600, 0x1f9d0, 0x20000, 0xfffd, 0xad, 0x600, 0x10ffff}
	bad := [][]byte{{0x80}, {0xbf}, {0xc0, 0x80}, {0xc1, 0xbf}, {0xe0, 0x80, 0x80},
		{0xed, 0xa0, 0x80}, {0xf4, 0x90, 0x80, 0x80}, {0xf5}, {0xff}, {0xe4}, {0xe4, 0xb8},
		{0xf0, 0x9f}, {0xf0, 0x9f, 0x98}, {0xc3}}
	seqs := []string{"\r\n", "\r", "\n", "\b", "\t", "\x1b[H", "\x1b[5;3H", "\x1b[2C",
		"\x1b[31m", "\x1b[1;44m", "\x1b[0m", "\x1b[4h", "\x1b[4l", "\x1b(0", "\x1b(B",
		"\x1b[?7l", "\x1b[?7h", "\x1b[2;5r", "\x1b[r", "\x1b[K", "\x1b[2J", "\x1b[3@"}
	var b []byte
	for len(b) < n {
		switch k := r.Intn(10); {
		case k < 6:
			b = utf8.AppendRune(b, runes[r.Intn(len(runes))])
		case k < 8:
			b = append(b, bad[r.Intn(len(bad))]...)
		default:
			b = append(b, seqs[r.Intn(len(seqs))]...)
		}
	}
	return b
}

// TestWriteUTF8MatchesWriteString feeds the same bytes to Write, which prints
// a whole UTF-8 sequence at once, and to WriteString, which decodes them a
// byte at a time, and requires the same cells, damage, work, version and
// history, whole and cut into the same pieces (so that sequences are split
// across calls).
func TestWriteUTF8MatchesWriteString(t *testing.T) {
	for seed := int64(1); seed <= 60; seed++ {
		in := utf8RunInput(seed, 4000)
		for _, sz := range [][2]int{{30, 8}, {7, 3}, {2, 2}, {1, 1}} {
			r := rand.New(rand.NewSource(seed))
			a, s := New(sz[0], sz[1]), New(sz[0], sz[1])
			a.SetScrollbackLimit(20)
			s.SetScrollbackLimit(20)
			for i := 0; i < len(in); {
				j := min(len(in), i+1+r.Intn(64))
				a.Write(in[i:j])
				s.WriteString(string(in[i:j]))
				if d := stateOf(a).differs(stateOf(s)); d != "[]" {
					t.Fatalf("seed %d, %dx%d, after %d bytes: Write and WriteString differ in %s", seed, sz[0], sz[1], j, d)
				}
				i = j
			}
		}
	}
}

// TestWriteUTF8TakesWholeSequences checks that the whole-sequence path is the
// one taken: a well-formed sequence is printed at once, an ill-formed one is
// left to the decoder.
func TestWriteUTF8TakesWholeSequences(t *testing.T) {
	tm := New(10, 2)
	tm.Write([]byte("é中\xe4"))
	if tm.utfNeed != 2 {
		t.Fatalf("a cut sequence at the end of Write: utfNeed = %d, want 2 (left to the decoder)", tm.utfNeed)
	}
	tm.Write([]byte("\xb8\xadx"))
	if got := screen(tm); !strings.HasPrefix(got, "é中中x\n") {
		t.Fatalf("screen = %q", got)
	}
}

// TestWriteUTF8AllocatesNothing: printing UTF-8 text allocates nothing.
func TestWriteUTF8AllocatesNothing(t *testing.T) {
	tm := New(80, 24)
	in := []byte("éèà ça 中文字 😀 ok\r\n")
	if n := testing.AllocsPerRun(100, func() { tm.Write(in) }); n != 0 {
		t.Fatalf("%v allocations per Write", n)
	}
}
