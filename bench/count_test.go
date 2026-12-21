package main

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseInstructions(t *testing.T) {
	got, err := parseInstructions("        1.56 real  1.5 user\n     24365057737  instructions retired\n  9 cycles elapsed\n")
	if err != nil || got != 24365057737 {
		t.Errorf("got %d, %v", got, err)
	}
	for _, bad := range []string{"", "1.0 real", "x instructions retired"} {
		noPanic(t, "parseInstructions", func() {
			if _, err := parseInstructions(bad); err == nil || !strings.Contains(err.Error(), "no \"instructions retired\"") {
				t.Errorf("parseInstructions(%q): %v", bad, err)
			}
		})
	}
	if _, err := parseInstructions("99999999999999999999999 instructions retired"); err == nil {
		t.Error("overflow accepted")
	}
}

func TestSpread3(t *testing.T) {
	if got := spread3([]uint64{9, 1, 5, 7, 3}); got != [3]uint64{1, 5, 9} {
		t.Errorf("odd: %v", got)
	}
	if got := spread3([]uint64{4}); got != [3]uint64{4, 4, 4} {
		t.Errorf("one: %v", got)
	}
}

func TestInstructionsRunsTheProgramUnderTime(t *testing.T) {
	exe := fake(t, "time")
	p := filepath.Join(t.TempDir(), "d.vt")
	if err := os.WriteFile(p, make([]byte, 100), 0o644); err != nil {
		t.Fatal(err)
	}
	n, err := instructions(exe, []string{"prog", "stream", "--data", p}, os.Environ())
	if err != nil || n != 1000+3*100 {
		t.Errorf("vt: %d %v", n, err)
	}
	n, err = instructions(exe, []string{"gh", "+terminal-stream", "--data=" + p}, nil)
	if err != nil || n != 500+100 {
		t.Errorf("ghostty: %d %v", n, err)
	}
	t.Setenv("VTBENCH_NOLINE", "1")
	if _, err := instructions(exe, []string{"p"}, os.Environ()); err == nil || !strings.Contains(err.Error(), "instructions retired") {
		t.Errorf("no line: %v", err)
	}
	t.Setenv("VTBENCH_FAIL", "1")
	if _, err := instructions(exe, []string{"p"}, os.Environ()); err == nil {
		t.Error("failing time accepted")
	}
	if _, err := instructions(filepath.Join(t.TempDir(), "no-time"), []string{"p"}, nil); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("missing time: %v", err)
	}
}

func TestCountCompareTable(t *testing.T) {
	exe := fake(t, "time")
	dir := t.TempDir()
	a := filepath.Join(dir, "a.vt")
	if err := os.WriteFile(a, make([]byte, 2_000_000), 0o644); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	c := countCfg{cfg: cfg{ghostty: exe, self: exe, files: []string{a}, cols: 80, rows: 24}, timeBin: exe, runs: 3}
	if err := countCompare(&out, c); err != nil {
		t.Fatal(err)
	}
	s := out.String()
	// net vt = 3 * size, net ghostty = size: ratio 3.00, in millions
	for _, w := range []string{"instructions retired (not a speed)", "3 runs each", "vt 1000  ghostty 500", "a.vt", "3.00"} {
		if !strings.Contains(s, w) {
			t.Errorf("table lacks %q:\n%s", w, s)
		}
	}
	if !strings.Contains(s, "6.0/6.0/6.0") || !strings.Contains(s, "2.0/2.0/2.0") {
		t.Errorf("spread columns wrong:\n%s", s)
	}
}

func TestCountCompareErrors(t *testing.T) {
	exe := fake(t, "time")
	p := filepath.Join(t.TempDir(), "a.vt")
	if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	c := countCfg{cfg: cfg{ghostty: exe, self: exe, files: []string{p}, cols: 80, rows: 24}, timeBin: exe, runs: 1}

	// the fake time does not run its argument: only a failing time fails a run
	t.Setenv("VTBENCH_FAIL", "1")
	if err := countCompare(&bytes.Buffer{}, c); err == nil {
		t.Error("failing time accepted")
	}
	// each side's failure is reported by its own guard
	for _, side := range []string{"vt", "gh"} {
		t.Setenv("VTBENCH_FAIL", side)
		var b bytes.Buffer
		if err := countCompare(&b, c); err == nil || b.Len() != 0 {
			t.Errorf("%s failing: err %v, output %q", side, err, b.String())
		}
	}
	t.Setenv("VTBENCH_FAIL", "")

	t.Setenv("TMPDIR", filepath.Join(t.TempDir(), "no-tmp"))
	noPanic(t, "countCompare without a temp dir", func() {
		if err := countCompare(&bytes.Buffer{}, c); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("temp dir: %v", err)
		}
	})
}

func TestCountCmdRefusesEmptyRequests(t *testing.T) {
	exe := fake(t, "time")
	p := filepath.Join(t.TempDir(), "a.vt")
	if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"count", "--ghostty-bench", exe, "--time", exe},
		{"count", "--ghostty-bench", exe, "--time", exe, "--data", p, "--runs", "0"},
	} {
		noPanic(t, strings.Join(args, " "), func() {
			if _, err := exec2(args...); err == nil || !strings.Contains(err.Error(), "--runs >= 1") {
				t.Errorf("%v: %v", args, err)
			}
		})
	}
}

func TestCountCmdEndToEnd(t *testing.T) {
	exe := fake(t, "time")
	p := filepath.Join(t.TempDir(), "a.vt")
	if err := os.WriteFile(p, make([]byte, 1000), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := exec2("count", "--ghostty-bench", exe, "--time", exe, "--data", p, "--runs", "2")
	if err != nil || !strings.Contains(out, "3.00") {
		t.Errorf("count: %v\n%s", err, out)
	}
}
