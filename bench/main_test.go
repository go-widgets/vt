package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParseLoad(t *testing.T) {
	cases := map[string]float64{
		"20:02  up 4 days, 22:43, 2 users, load averages: 5.85 5.57 5.35": 5.85,
		"20:02  up 1 day, load averages: 0,52 0,40 0,30":                  0.52,
	}
	for in, want := range cases {
		got, err := parseLoad(in)
		if err != nil || got != want {
			t.Errorf("parseLoad(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "no such", "load average: x y z"} {
		if _, err := parseLoad(bad); err == nil {
			t.Errorf("parseLoad(%q) accepted", bad)
		}
	}
}

func TestSummarize(t *testing.T) {
	ms := time.Millisecond
	if got := summarize([]time.Duration{9 * ms, 1 * ms, 5 * ms}); got != (summary{1 * ms, 5 * ms, 9 * ms}) {
		t.Errorf("odd: %+v", got)
	}
	if got := summarize([]time.Duration{4 * ms, 2 * ms, 8 * ms, 6 * ms}); got.Median != 5*ms {
		t.Errorf("even: %+v", got)
	}
	if got := summarize(nil); got != (summary{}) {
		t.Errorf("empty: %+v", got)
	}
}

// writeInput writes n lines of plain text, each shorter than the screen.
func writeInput(t *testing.T, name string, n int) (string, string) {
	t.Helper()
	var sb strings.Builder
	var lines []string
	for i := 0; i < n; i++ {
		l := "line " + strings.Repeat("x", i%40) + string(rune('A'+i%26))
		lines = append(lines, l)
		sb.WriteString(l + "\r\n")
	}
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(sb.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	return p, strings.Join(lines, "\n")
}

// The speed is not that of a wrong result: after plain lines the screen
// must hold the last lines of the input, in order, whatever the scrollback.
func TestStreamScreenHoldsTheLastLines(t *testing.T) {
	const rows = 10
	path, text := writeInput(t, "plain.vt", 500)
	all := strings.Split(text, "\n")
	want := strings.Join(all[len(all)-(rows-1):], "\n") + "\n\n"
	for _, sb := range []string{"0", "100"} {
		var out bytes.Buffer
		c := RootCmd()
		c.SetOut(&out)
		c.SetErr(&out)
		c.SetArgs([]string{"stream", "--data", path, "--rows", "10", "--cols", "120", "--scrollback-lines", sb, "--dump"})
		if err := c.Execute(); err != nil {
			t.Fatal(err)
		}
		if out.String() != want {
			t.Errorf("scrollback %s: screen = %q, want %q", sb, out.String(), want)
		}
	}
}

func TestStreamStats(t *testing.T) {
	path, _ := writeInput(t, "plain.vt", 2000)
	var out bytes.Buffer
	c := RootCmd()
	c.SetOut(&out)
	c.SetArgs([]string{"stream", "--data", path})
	if err := c.Execute(); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out.String(), "bytes=") || !strings.Contains(out.String(), "mallocs=") {
		t.Errorf("stats = %q", out.String())
	}
	pf := filepath.Join(t.TempDir(), "cpu.prof")
	c = RootCmd()
	c.SetOut(&out)
	c.SetArgs([]string{"stream", "--data", path, "--cpuprofile", pf})
	if err := c.Execute(); err != nil {
		t.Fatal(err)
	}
	if st, err := os.Stat(pf); err != nil || st.Size() == 0 {
		t.Errorf("no profile written: %v", err)
	}
	c = RootCmd()
	c.SetOut(&out)
	c.SetErr(&out)
	c.SetArgs([]string{"stream", "--data", path, "--cpuprofile", "/nonexistent-dir/p"})
	if err := c.Execute(); err == nil {
		t.Error("unwritable profile accepted")
	}
	if _, _, err := streamFile(filepath.Join(t.TempDir(), "missing"), 80, 24, 0); err == nil {
		t.Error("missing file accepted")
	}
}

func TestGenCutsAnEndlessGenerator(t *testing.T) {
	out := filepath.Join(t.TempDir(), "g.vt")
	c := RootCmd()
	c.SetOut(&bytes.Buffer{})
	c.SetArgs([]string{"gen", "--size", "100000", "--out", out, "--", "/usr/bin/yes", "abc"})
	if err := c.Execute(); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(out)
	if err != nil || len(b) != 100000 || !strings.HasPrefix(string(b), "abc\nabc\n") {
		t.Fatalf("got %d bytes, err %v", len(b), err)
	}
	// A generator that stops early is an error, not a short corpus.
	if err := genFile([]string{"/usr/bin/true"}, 10, out); err == nil {
		t.Error("short generator accepted")
	}
	if err := genFile([]string{"/nonexistent-gen"}, 10, out); err == nil {
		t.Error("missing generator accepted")
	}
	if err := genFile([]string{"/usr/bin/yes"}, 10, "/nonexistent-dir/x"); err == nil {
		t.Error("unwritable output accepted")
	}
	c = RootCmd()
	c.SetOut(&bytes.Buffer{})
	c.SetErr(&bytes.Buffer{})
	c.SetArgs([]string{"gen", "--size", "0", "--out", out, "--", "/usr/bin/yes"})
	if err := c.Execute(); err == nil {
		t.Error("size 0 accepted")
	}
}

// compare runs end to end with /usr/bin/true standing in for ghostty-bench
// (it ignores its arguments) and the test binary's own `stream` for vt.
func TestCompareInterleaves(t *testing.T) {
	path, _ := writeInput(t, "plain.vt", 200)
	var out bytes.Buffer
	// A failing child must surface rather than be timed as a result.
	err := compare(&out, cfg{ghostty: "/usr/bin/false", self: "/usr/bin/true", files: []string{path}, rounds: 2,
		cols: 80, rows: 24, maxLoad: 1e9})
	if err == nil {
		t.Fatal("a failing child was timed as a result")
	}
	var strict bytes.Buffer
	err = compare(&strict, cfg{ghostty: "/usr/bin/true", self: "/usr/bin/true", files: []string{path}, rounds: 3,
		cols: 80, rows: 24, maxLoad: -1})
	if err == nil || !strings.Contains(err.Error(), "discarded") {
		t.Errorf("load above the bound not discarded: %v", err)
	}
	var ok bytes.Buffer
	if err := compare(&ok, cfg{ghostty: "/usr/bin/true", self: "/usr/bin/true", files: []string{path}, rounds: 3,
		cols: 80, rows: 24, maxLoad: 1e9}); err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{"load before", "load after", "baseline", "plain.vt"} {
		if !strings.Contains(ok.String(), w) {
			t.Errorf("table lacks %q:\n%s", w, ok.String())
		}
	}
}
