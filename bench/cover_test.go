package main

import (
	"os"
	"strings"
	"testing"

	"github.com/go-widgets/vt"
)

// main exits 1 when the command fails, and does not exit when it succeeds.
func TestMainExitStatus(t *testing.T) {
	oldArgs, oldExit := os.Args, osExit
	t.Cleanup(func() { os.Args, osExit = oldArgs, oldExit })
	for _, tc := range []struct {
		args []string
		want int // -1: osExit not called
	}{
		{[]string{"vtbench", "--no-such-flag"}, 1},
		{[]string{"vtbench", "--help"}, -1},
	} {
		got := -1
		osExit = func(code int) { got = code }
		os.Args = tc.args
		main()
		if got != tc.want {
			t.Errorf("%v: exit %d, want %d", tc.args[1:], got, tc.want)
		}
	}
}

// A wide character takes two cells; the second is a continuation that dump
// must skip, or the text gains a blank after every wide character.
func TestDumpSkipsWideContinuations(t *testing.T) {
	term := vt.New(6, 2)
	term.Write([]byte("漢x"))
	if got, want := dump(term), "漢x\n\n"; got != want {
		t.Errorf("dump = %q, want %q", got, want)
	}
}

// dump is a debugging view of the grid: concealed text (SGR 8) keeps its
// runes there, unlike vt's Text, which blanks them for a user's selection.
func TestDumpShowsConcealedText(t *testing.T) {
	term := vt.New(8, 1)
	term.Write([]byte("a\x1b[8mbc\x1b[28md"))
	if got, want := dump(term), "abcd\n"; got != want {
		t.Errorf("dump = %q, want %q", got, want)
	}
	if got, want := term.Text(vt.Pos{}, vt.Pos{Line: 0, Col: 7}), "a  d"; got != want {
		t.Errorf("Text = %q, want %q: the test no longer contrasts dump with Text", got, want)
	}
}

// No Term path stores a NUL rune today, so the cell is built by hand: dump
// must write it as a blank, as vt's own Text does, not as a NUL byte.
func TestCellRuneWritesNULAsBlank(t *testing.T) {
	if got := cellRune(vt.Cell{}); got != ' ' {
		t.Errorf("cellRune(zero Cell) = %q, want ' '", got)
	}
	if got := cellRune(vt.Cell{R: 'x'}); got != 'x' {
		t.Errorf("cellRune('x') = %q, want 'x'", got)
	}
}

// run, end to end through cobra, with fakes on both sides: the table names
// each input and the buffered output is flushed.
func TestRunCmdEndToEnd(t *testing.T) {
	stubLoad(t, func() (float64, error) { return 1, nil })
	path, _ := writeInput(t, "plain.vt", 5)
	t.Setenv("VTBENCH_LOG", path+".log")
	exe := fake(t, "log")
	out, err := exec2("run", "--ghostty-bench", exe, "--self", exe, "--data", path, "--rounds", "1", "--max-load", "1e9")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"load before:", "load after:", "baseline (empty file) median:", shortName(path)} {
		if !strings.Contains(out, want) {
			t.Errorf("run output lacks %q:\n%s", want, out)
		}
	}
}
