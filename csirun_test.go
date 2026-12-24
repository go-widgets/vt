package vt

import (
	"fmt"
	"math/rand"
	"slices"
	"strconv"
	"testing"
)

// csiRunInput is a random stream of text and CSI sequences: SGR in the
// semicolon and colon forms, cursor moves, erases, modes, scroll regions,
// queries that are answered; with private markers, empty, huge and too many
// parameters; and sequences that csiRun must leave to the byte parser (an
// intermediate, a control, DEL, ESC, a second marker, a byte above 0x7e, a
// final that is not one).
func csiRunInput(seed int64, n int) []byte {
	r := rand.New(rand.NewSource(seed))
	text := []string{"a", "Zq", "héllo", "中", "\r\n", "\n", "\r", "\t", "\b", "😀", "x y z "}
	finals := []byte("mmmmmHJKABCDEFGdfrhlsu@PLMSTXZ`abecngpqt")
	privs := []byte("<=>?")
	odd := [][]byte{{' '}, {'$'}, {'!'}, {'"'}, {'\n'}, {'\r'}, {0x7f}, {0x1b}, {0x18},
		{0x80}, {0xc3, 0xa9}, {'?'}, {'>'}, {0x07}}
	var b []byte
	for len(b) < n {
		if r.Intn(3) == 0 {
			b = append(b, text[r.Intn(len(text))]...)
			continue
		}
		b = append(b, 0x1b, '[')
		if r.Intn(5) == 0 {
			b = append(b, privs[r.Intn(len(privs))])
		}
		np := r.Intn(6)
		if r.Intn(20) == 0 {
			np = maxParams + r.Intn(8)
		}
		for k := 0; k < np; k++ {
			if k > 0 {
				if r.Intn(4) == 0 {
					b = append(b, ':')
				} else {
					b = append(b, ';')
				}
			}
			switch r.Intn(8) {
			case 0: // empty
			case 1:
				b = strconv.AppendInt(b, int64(r.Intn(1<<20)), 10)
			case 2:
				b = append(b, "38;2;"...)
				b = strconv.AppendInt(b, int64(r.Intn(300)), 10)
			case 3:
				b = append(b, "48:5:"...)
				b = strconv.AppendInt(b, int64(r.Intn(300)), 10)
			default:
				b = strconv.AppendInt(b, int64(r.Intn(110)), 10)
			}
		}
		if r.Intn(8) == 0 {
			b = append(b, odd[r.Intn(len(odd))]...)
		}
		b = append(b, finals[r.Intn(len(finals))])
	}
	return b
}

// parserState is what the parser and the pen hold between two bytes, beyond
// what stateOf compares.
func parserState(tm *Term) string {
	n := min(tm.nparams, maxParams)
	return fmt.Sprintf("st=%d priv=%d inter=%d n=%d have=%v params=%v seps=%v pen=%v modes=%v saved=%v/%v cs=%v gl=%d ins=%v aw=%v or=%v reg=%d,%d lnm=%v tabs=%v last=%d",
		tm.st, tm.priv, tm.inter, tm.nparams, tm.haveNum, tm.params[:n], tm.seps[:n], tm.p, tm.modes,
		tm.savedMain, tm.savedAlt, tm.charsets, tm.gl, tm.insert, tm.autowrap, tm.origin,
		tm.top, tm.bot, tm.lnm, tm.tabs, tm.last)
}

// TestWriteCSIMatchesWriteString feeds the same bytes to Write, which runs a
// whole CSI sequence at once, and to WriteString, which parses it a byte at a
// time, and requires the same screen, damage, work, version, history, parser
// state, pen, modes and answers, whole and cut into random pieces (so that
// sequences are split across calls).
func TestWriteCSIMatchesWriteString(t *testing.T) {
	taken := uint64(0)
	for seed := int64(1); seed <= 60; seed++ {
		in := csiRunInput(seed, 4000)
		for _, sz := range [][2]int{{30, 8}, {7, 3}, {1, 1}} {
			r := rand.New(rand.NewSource(seed))
			a, s := New(sz[0], sz[1]), New(sz[0], sz[1])
			a.SetScrollbackLimit(20)
			s.SetScrollbackLimit(20)
			var ra, rs []byte
			a.SetReply(func(p []byte) { ra = append(ra, p...) })
			s.SetReply(func(p []byte) { rs = append(rs, p...) })
			for i := 0; i < len(in); {
				j := min(len(in), i+1+r.Intn(64))
				a.Write(in[i:j])
				s.WriteString(string(in[i:j]))
				if d := stateOf(a).differs(stateOf(s)); d != "[]" {
					t.Fatalf("seed %d, %dx%d, after %d bytes: Write and WriteString differ in %s", seed, sz[0], sz[1], j, d)
				}
				if pa, ps := parserState(a), parserState(s); pa != ps {
					t.Fatalf("seed %d, %dx%d, after %d bytes: parser state\nWrite       %s\nWriteString %s", seed, sz[0], sz[1], j, pa, ps)
				}
				if !slices.Equal(ra, rs) {
					t.Fatalf("seed %d, %dx%d, after %d bytes: answers %q, want %q", seed, sz[0], sz[1], j, ra, rs)
				}
				i = j
			}
			taken += a.csiTaken
			if s.csiTaken != 0 {
				t.Fatalf("WriteString ran %d sequences through csiRun", s.csiTaken)
			}
		}
	}
	if taken == 0 {
		t.Fatal("csiRun never ran: the test compares the byte parser with itself")
	}
}

// TestWriteCSIReplyWritesBack has the reply handler write back into the
// terminal while csi runs, as a program echoing its answers would: the byte
// parser is still in stCSI then, so the digit written back extends the
// sequence instead of being printed. csiRun must show the handler that same
// state.
func TestWriteCSIReplyWritesBack(t *testing.T) {
	for _, in := range []string{"ab\x1b[6ncd", "\x1b[c", "x\x1b[5n\x1b[?6n"} {
		a, s := New(20, 5), New(20, 5)
		a.SetReply(func([]byte) { a.Write([]byte("7")) })
		s.SetReply(func([]byte) { s.WriteString("7") })
		a.Write([]byte(in))
		s.WriteString(in)
		if a.csiTaken == 0 {
			t.Fatalf("%q: csiRun never ran", in)
		}
		if d := stateOf(a).differs(stateOf(s)); d != "[]" {
			t.Errorf("%q: Write and WriteString differ in %s", in, d)
		}
		if pa, ps := parserState(a), parserState(s); pa != ps {
			t.Errorf("%q: parser state\nWrite       %s\nWriteString %s", in, pa, ps)
		}
	}
}

// TestWriteCSITakesWholeSequences checks which sequences csiRun runs and which
// it leaves to the byte parser.
func TestWriteCSITakesWholeSequences(t *testing.T) {
	for _, c := range []struct {
		in   string
		want uint64
	}{
		{"\x1b[m", 1},
		{"\x1b[1;31mx\x1b[0m", 2},
		{"\x1b[38:2::1:2:3m", 1},
		{"\x1b[?25l\x1b[?25h", 2},
		{"\x1b[>c", 1},
		{"\x1b[;H", 1},
		{"\x1b[", 0},          // cut: the byte parser keeps it
		{"\x1b[31", 0},        // cut after a parameter
		{"\x1b[?", 0},         // cut after the marker
		{"\x1b[2 q", 0},       // an intermediate
		{"\x1b[!p", 0},        // an intermediate first
		{"\x1b[1\n2H", 0},     // a control inside
		{"\x1b[1\x7fm", 0},    // DEL inside
		{"\x1b[1?m", 0},       // a marker after a parameter
		{"\x1b[??m", 0},       // a second marker
		{"\x1b[1\xc3m", 0},    // a byte above 0x7e
		{"\x1b[1\x1b[m", 0},   // ESC inside: both read a byte at a time, from the first ESC
		{"\x1bM\x1b(0", 0},    // not CSI
		{"\x1b]0;t\x07", 0},   // OSC
		{"x\x1b[Ky\x1b[K", 2}, // after text
	} {
		tm := New(20, 5)
		tm.Write([]byte(c.in))
		if tm.csiTaken != c.want {
			t.Errorf("%q: csiRun ran %d sequences, want %d", c.in, tm.csiTaken, c.want)
		}
	}
}

// TestWriteCSIValues checks what csiRun stores, against the byte parser's
// rules: an empty parameter, the 65535 clamp, the colon separator, the
// parameter table's limit, a private marker.
func TestWriteCSIValues(t *testing.T) {
	tm := New(20, 5)
	tm.Write([]byte("\x1b[38:2::10:20:30m"))
	if tm.p.fg != RGB(10, 20, 30) {
		t.Errorf("colon RGB: fg = %v", tm.p.fg)
	}
	tm.Write([]byte("\x1b[999999;1;;7m"))
	if tm.nparams != 4 || tm.params[0] != 65535 || tm.params[1] != 1 || tm.params[2] != 0 || tm.params[3] != 7 {
		t.Errorf("params = %v (n %d)", tm.params[:tm.nparams], tm.nparams)
	}
	if tm.p.a != Inverse { // the empty parameter is 0, a reset after the bold

		t.Errorf("attrs = %v", tm.p.a)
	}
	tm.Write([]byte("\x1b[?1049h"))
	if tm.priv != '?' || !tm.useAlt {
		t.Errorf("priv %q useAlt %v", tm.priv, tm.useAlt)
	}
	var long []byte
	long = append(long, "\x1b["...)
	for k := 0; k < maxParams+5; k++ {
		long = strconv.AppendInt(long, int64(k), 10)
		long = append(long, ';')
	}
	long = append(long, "12m"...)
	tm.Write(long)
	if tm.nparams != maxParams || tm.params[maxParams-1] != 65535 {
		t.Errorf("overflow: n %d, last %d", tm.nparams, tm.params[maxParams-1])
	}
}

// TestWriteCSIAllocatesNothing: styled text allocates nothing.
func TestWriteCSIAllocatesNothing(t *testing.T) {
	tm := New(80, 24)
	in := []byte("\x1b[1;38;2;10;20;30;48;5;9mstyled\x1b[0m \x1b[3;4H\x1b[K\x1b[?25l\r\n")
	if n := testing.AllocsPerRun(100, func() { tm.Write(in) }); n != 0 {
		t.Fatalf("%v allocations per Write", n)
	}
}
