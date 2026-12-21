package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/go-hamadryad/hamadryad/cobra"
)

// The instruction count of a process does not depend on how busy the machine
// is, unlike its wall time, so it can be compared while other jobs run. It is
// a count of instructions retired (macOS `time -l`), not a speed: two programs
// retiring the same count can still differ in time (cache misses, SIMD width).

var instrRE = regexp.MustCompile(`(\d+)\s+instructions retired`)

// parseInstructions reads the "instructions retired" line of `time -l` output.
func parseInstructions(s string) (uint64, error) {
	m := instrRE.FindStringSubmatch(s)
	if m == nil {
		return 0, fmt.Errorf("no \"instructions retired\" line in %q", s)
	}
	return strconv.ParseUint(m[1], 10, 64)
}

// instructions runs argv under `timeBin -l` and returns its instructions retired.
func instructions(timeBin string, argv, env []string) (uint64, error) {
	cmd := exec.Command(timeBin, append([]string{"-l"}, argv...)...)
	var errb strings.Builder
	cmd.Stdout = io.Discard
	cmd.Stderr = &errb
	cmd.Env = env
	if err := cmd.Run(); err != nil {
		return 0, fmt.Errorf("%v: %w: %s", argv, err, errb.String())
	}
	return parseInstructions(errb.String())
}

// spread3 is the minimum, median and maximum of v (v is not empty).
func spread3(v []uint64) [3]uint64 {
	s := slices.Clone(v)
	slices.Sort(s)
	return [3]uint64{s[0], s[len(s)/2], s[len(s)-1]}
}

type countCfg struct {
	cfg
	timeBin string
	runs    int
}

// countCompare runs every file c.runs times on each side, after an empty-file
// baseline, and prints the instruction counts, their spread, and the ratio of
// the counts net of each side's empty-file baseline.
func countCompare(out io.Writer, c countCfg) error {
	empty, err := emptyFile()
	if err != nil {
		return err
	}
	defer os.Remove(empty)

	vtEnv := append(os.Environ(), "GOMAXPROCS=1")
	all := append([]string{empty}, c.files...)
	got := map[[2]int][]uint64{} // [file, side] side 0 = vt, 1 = ghostty
	for r := 0; r < c.runs; r++ {
		for i, file := range all {
			n, err := instructions(c.timeBin, c.vtArgv(file), vtEnv)
			if err != nil {
				return err
			}
			got[[2]int{i, 0}] = append(got[[2]int{i, 0}], n)
			n, err = instructions(c.timeBin, c.ghosttyArgv(file), nil)
			if err != nil {
				return err
			}
			got[[2]int{i, 1}] = append(got[[2]int{i, 1}], n)
		}
	}
	baseVT := int64(spread3(got[[2]int{0, 0}])[1])
	baseGH := int64(spread3(got[[2]int{0, 1}])[1])
	fmt.Fprintf(out, "instructions retired (not a speed), %d runs each, median of the empty file: vt %d  ghostty %d\n\n", c.runs, baseVT, baseGH)
	fmt.Fprintf(out, "%-14s %26s %26s %12s %12s %9s\n", "input", "vt min/med/max (M)", "ghostty min/med/max (M)", "vt net (M)", "gh net (M)", "net vt/gh")
	m := func(v [3]uint64) string {
		return fmt.Sprintf("%.1f/%.1f/%.1f", float64(v[0])/1e6, float64(v[1])/1e6, float64(v[2])/1e6)
	}
	for i, file := range c.files {
		v := spread3(got[[2]int{i + 1, 0}])
		g := spread3(got[[2]int{i + 1, 1}])
		nv, ng := int64(v[1])-baseVT, int64(g[1])-baseGH
		fmt.Fprintf(out, "%-14s %26s %26s %12.1f %12.1f %s\n", shortName(file), m(v), m(g), float64(nv)/1e6, float64(ng)/1e6, ratio(float64(nv), float64(ng), 9))
	}
	return nil
}

func countCmd() *cobra.Command {
	var ghostty, self, timeBin string
	var files []string
	var runs, cols, rows, scrollbackBytes, scrollbackLines int
	c := &cobra.Command{
		Use:   "count",
		Short: "compare instructions retired against ghostty-bench (load-insensitive; not a speed)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if len(files) == 0 || runs < 1 {
				return errors.New("at least one --data file and --runs >= 1 are required")
			}
			self, err := selfPath(self)
			if err != nil {
				return err
			}
			return countCompare(cmd.OutOrStdout(), countCfg{cfg{ghostty, self, files, 0, cols, rows, scrollbackBytes, scrollbackLines, 0}, timeBin, runs})
		},
	}
	f := c.Flags()
	f.StringVar(&ghostty, "ghostty-bench", "", "path of the ghostty-bench binary")
	f.StringVar(&self, "self", "", "path of this binary for the vt side (default: itself)")
	f.StringVar(&timeBin, "time", "/usr/bin/time", "time(1) that prints `instructions retired` with -l")
	f.StringArrayVar(&files, "data", nil, "input file (repeatable)")
	f.IntVar(&runs, "runs", 5, "runs per side and file")
	f.IntVar(&cols, "cols", 120, "terminal columns")
	f.IntVar(&rows, "rows", 80, "terminal rows")
	f.IntVar(&scrollbackBytes, "scrollback-max-bytes", 0, "ghostty scrollback budget (0 = none)")
	f.IntVar(&scrollbackLines, "scrollback-lines", 0, "vt scrollback limit in lines")
	_ = c.MarkFlagRequired("ghostty-bench")
	return c
}
