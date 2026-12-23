// Command vtbench compares the throughput of go-widgets/vt with ghostty's
// own `ghostty-bench +terminal-stream`, on the same input files.
//
// ghostty-bench prints nothing and is meant to be timed from outside
// (src/benchmark/AGENTS.md recommends hyperfine), so both programs are timed
// the same way here: one child process per run, wall clock, interleaved
// rounds, with an empty-file baseline subtracted to remove start-up and
// terminal creation.
//
//	vtbench stream --data f.vt      the vt side: one pass of f over a Term
//	vtbench run --ghostty-bench B --data a.vt --data b.vt
package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"runtime/pprof"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-hamadryad/hamadryad/cobra"
	"github.com/go-widgets/vt"
)

var osExit = os.Exit

// chunk is the read size of ghostty's benchmark (termio buffer_capacity).
const chunk = 64 * 1024

func main() {
	if err := RootCmd().Execute(); err != nil {
		osExit(1)
	}
}

// RootCmd builds the command tree.
func RootCmd() *cobra.Command {
	root := &cobra.Command{Use: "vtbench", Short: "vt vs ghostty-bench terminal-stream", SilenceUsage: true}
	root.AddCommand(streamCmd(), runCmd(), genCmd(), countCmd())
	return root
}

// streamStats is what one vt pass measured.
type streamStats struct {
	Bytes   int64
	Elapsed time.Duration
	Mallocs uint64
}

// streamFile feeds the file to a fresh Term in 64 KiB reads, like
// ghostty's step(), and returns the terminal.
func streamFile(path string, cols, rows, scrollback int) (*vt.Term, streamStats, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, streamStats{}, err
	}
	defer f.Close()
	t := vt.New(cols, rows)
	t.SetScrollbackLimit(scrollback)
	size, err := fileSize(f)
	if err != nil {
		return nil, streamStats{}, err
	}
	buf := make([]byte, chunk)
	var st streamStats
	var m0, m1 runtime.MemStats
	runtime.ReadMemStats(&m0)
	start := time.Now()
	// The loop is bounded by the file's size, so a wrong exit test shows as
	// a wrong answer (the error below), never as a loop that does not end.
	done := false
	for i := int64(0); i <= size/chunk+1 && !done; i++ {
		n, err := io.ReadFull(f, buf)
		if n > 0 {
			t.Write(buf[:n])
			st.Bytes += int64(n)
		}
		switch {
		case err == nil:
		case errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF):
			done = true
		default:
			return nil, st, err
		}
	}
	if !done {
		return nil, st, fmt.Errorf("%s: no end of file after %d bytes", path, st.Bytes)
	}
	st.Elapsed = time.Since(start)
	runtime.ReadMemStats(&m1)
	st.Mallocs = m1.Mallocs - m0.Mallocs
	return t, st, nil
}

// dump is the screen as text: one line per row, trailing blanks trimmed.
//
// It shows what the grid STORES, for debugging, not what a user sees: a
// concealed cell (SGR 8, Hidden) keeps its rune here, where vt's Text copies
// it as a blank. Attributes cost nothing to ignore, so this is also the
// cheapest dump.
func dump(t *vt.Term) string {
	var sb strings.Builder
	for y := 0; y < t.Rows(); y++ {
		var line []rune
		for x := 0; x < t.Cols(); x++ {
			c := t.Cell(y, x)
			if c.Wide == 2 { // a wide tail holds no rune
				continue
			}
			line = append(line, cellRune(c))
		}
		sb.WriteString(strings.TrimRight(string(line), " "))
		sb.WriteByte('\n')
	}
	return sb.String()
}

// cellRune is the rune dump writes for a cell. vt counts a NUL rune as a blank
// (blankCell in vt.go, Text in text.go), so dump writes a space for it too,
// never a NUL byte that a later TrimRight would keep.
func cellRune(c vt.Cell) rune {
	if c.R == 0 {
		return ' '
	}
	return c.R
}

func streamCmd() *cobra.Command {
	var data string
	var cols, rows, scrollback int
	var doDump bool
	var prof string
	c := &cobra.Command{
		Use:   "stream",
		Short: "feed one file to a vt.Term; print stats (and the screen with --dump)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if prof != "" {
				pf, err := os.Create(prof)
				if err != nil {
					return err
				}
				defer pf.Close()
				if err := pprof.StartCPUProfile(pf); err != nil {
					return err
				}
				defer pprof.StopCPUProfile()
			}
			t, st, err := streamFile(data, cols, rows, scrollback)
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if doDump {
				_, err = io.WriteString(out, dump(t))
				return err
			}
			_, err = fmt.Fprintf(out, "bytes=%d ns=%d mallocs=%d\n", st.Bytes, st.Elapsed.Nanoseconds(), st.Mallocs)
			return err
		},
	}
	f := c.Flags()
	f.StringVar(&data, "data", "", "input file")
	f.IntVar(&cols, "cols", 120, "terminal columns (ghostty default 120)")
	f.IntVar(&rows, "rows", 80, "terminal rows (ghostty default 80)")
	f.IntVar(&scrollback, "scrollback-lines", 0, "history lines kept")
	f.BoolVar(&doDump, "dump", false, "print the final screen instead of stats")
	f.StringVar(&prof, "cpuprofile", "", "write a CPU profile of the pass to this file")
	_ = c.MarkFlagRequired("data")
	return c
}

// genFile runs the generator argv and keeps its first size bytes in out.
// ghostty-gen writes forever and stops when its stdout closes, so the
// bounded corpus is cut here, once, and both programs then read the file.
func genFile(argv []string, size int64, out string) error {
	f, err := os.Create(out)
	if err != nil {
		return err
	}
	return genTo(argv, size, f)
}

// genTo is genFile into any closable writer; it closes w.
func genTo(argv []string, size int64, w io.WriteCloser) error {
	ctx, cancel := context.WithTimeout(context.Background(), genTimeout)
	defer cancel()
	lw := &limitWriter{w: w, left: size, cancel: cancel}
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Stdout = lw
	runErr := cmd.Run()
	closeErr := w.Close()
	switch {
	case lw.err != nil:
		return lw.err
	case closeErr != nil:
		return closeErr
	case lw.n < size:
		if runErr == nil {
			runErr = io.ErrUnexpectedEOF
		}
		return fmt.Errorf("generator gave %d of %d bytes: %w", lw.n, size, runErr)
	}
	return nil
}

// limitWriter passes on the first `left` bytes, then stops the generator.
type limitWriter struct {
	w      io.Writer
	left   int64
	n      int64
	cancel func()
	err    error
}

func (l *limitWriter) Write(p []byte) (int, error) {
	take := min(int64(len(p)), l.left)
	k, err := l.w.Write(p[:take])
	l.n += int64(k)
	l.left -= int64(k)
	if err != nil {
		l.err = err
		l.cancel()
		return k, err
	}
	if l.left == 0 {
		l.cancel()
	}
	return len(p), nil
}

func genCmd() *cobra.Command {
	var size int64
	var out string
	c := &cobra.Command{
		Use:   "gen --size N --out FILE -- ghostty-gen +styled --seed=1 ...",
		Short: "keep the first N bytes of an endless generator in FILE",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			if size <= 0 {
				return errors.New("--size must be positive")
			}
			return genFile(args, size, out)
		},
	}
	c.Flags().Int64Var(&size, "size", 64<<20, "bytes to keep")
	c.Flags().StringVar(&out, "out", "", "output file")
	_ = c.MarkFlagRequired("out")
	return c
}

// loadAvg1 reads the 1-minute load average from `uptime`.
func loadAvg1() (float64, error) {
	out, err := exec.Command(uptimeBin).Output()
	if err != nil {
		return 0, err
	}
	return parseLoad(string(out))
}

// uptimeBin, loadAvg and executable are replaced by the tests.
var (
	uptimeBin  = "uptime"
	loadAvg    = loadAvg1
	executable = os.Executable
	fileSize   = func(f *os.File) (int64, error) {
		info, err := f.Stat()
		if err != nil {
			return 0, err
		}
		return info.Size(), nil
	}
	// genTimeout bounds a generator that ignores the end of its output.
	genTimeout = 10 * time.Minute
)

// loadRE: macOS separates the three figures with spaces, and a French locale
// writes the decimal point as a comma.
var loadRE = regexp.MustCompile(`load averages?:\s*(\d+(?:[.,]\d+)?)`)

func parseLoad(s string) (float64, error) {
	m := loadRE.FindStringSubmatch(s)
	if m == nil {
		return 0, fmt.Errorf("no load average in %q", s)
	}
	return strconv.ParseFloat(strings.ReplaceAll(m[1], ",", "."), 64)
}

// selfPath is self, or this program's own path when self is empty.
func selfPath(self string) (string, error) {
	if self != "" {
		return self, nil
	}
	return executable()
}

// emptyFile creates the empty input of the baseline; remove it when done.
func emptyFile() (string, error) {
	f, err := os.CreateTemp("", "vtbench-empty-*")
	if err != nil {
		return "", err
	}
	f.Close()
	return f.Name(), nil
}

// summary is the spread of one series of wall times.
type summary struct{ Min, Median, Max time.Duration }

func summarize(d []time.Duration) summary {
	if len(d) == 0 {
		return summary{}
	}
	s := slices.Clone(d)
	slices.Sort(s)
	var med time.Duration
	if n := len(s); n%2 == 1 {
		med = s[n/2]
	} else {
		med = (s[n/2-1] + s[n/2]) / 2
	}
	return summary{s[0], med, s[len(s)-1]}
}

// wall runs argv once and returns its wall time. dir/env are the child's.
func wall(argv []string, env []string) (time.Duration, error) {
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Stdin = nil
	cmd.Stdout = io.Discard
	var errb strings.Builder
	cmd.Stderr = &errb
	if env != nil {
		cmd.Env = env
	}
	start := time.Now()
	err := cmd.Run()
	d := time.Since(start)
	if err != nil {
		return d, fmt.Errorf("%v: %w: %s", argv, err, errb.String())
	}
	return d, nil
}

func runCmd() *cobra.Command {
	var ghostty, self string
	var files []string
	var rounds, cols, rows, scrollbackBytes, scrollbackLines int
	var maxLoad float64
	c := &cobra.Command{
		Use:   "run",
		Short: "interleaved wall-clock comparison against ghostty-bench",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if len(files) == 0 {
				return errors.New("at least one --data file is required")
			}
			self, err := selfPath(self)
			if err != nil {
				return err
			}
			out := bufio.NewWriter(cmd.OutOrStdout())
			defer out.Flush()
			return compare(out, cfg{ghostty, self, files, rounds, cols, rows, scrollbackBytes, scrollbackLines, maxLoad})
		},
	}
	f := c.Flags()
	f.StringVar(&ghostty, "ghostty-bench", "", "path of the ghostty-bench binary")
	f.StringVar(&self, "self", "", "path of this binary for the vt side (default: itself)")
	f.StringArrayVar(&files, "data", nil, "input file (repeatable)")
	f.IntVar(&rounds, "rounds", 7, "interleaved rounds")
	f.IntVar(&cols, "cols", 120, "terminal columns")
	f.IntVar(&rows, "rows", 80, "terminal rows")
	f.IntVar(&scrollbackBytes, "scrollback-max-bytes", 0, "ghostty scrollback budget (0 = none)")
	f.IntVar(&scrollbackLines, "scrollback-lines", 0, "vt scrollback limit in lines")
	f.Float64Var(&maxLoad, "max-load", 8, "discard a series when the 1-min load exceeds this")
	_ = c.MarkFlagRequired("ghostty-bench")
	return c
}

type cfg struct {
	ghostty, self                        string
	files                                []string
	rounds, cols, rows, sbBytes, sbLines int
	maxLoad                              float64
}

func (c cfg) vtArgv(file string) []string {
	return []string{c.self, "stream", "--data", file, "--cols", strconv.Itoa(c.cols),
		"--rows", strconv.Itoa(c.rows), "--scrollback-lines", strconv.Itoa(c.sbLines)}
}

func (c cfg) ghosttyArgv(file string) []string {
	return []string{c.ghostty, "+terminal-stream", "--data=" + file,
		"--terminal-cols=" + strconv.Itoa(c.cols), "--terminal-rows=" + strconv.Itoa(c.rows),
		"--scrollback-max-bytes=" + strconv.Itoa(c.sbBytes)}
}

// compare runs every file `rounds` times, vt and ghostty interleaved (the
// order alternating per round), after an empty-file baseline of each.
func compare(out io.Writer, c cfg) error {
	empty, err := emptyFile()
	if err != nil {
		return err
	}
	defer os.Remove(empty)

	// GOMAXPROCS=1 for the vt child; ghostty's benchmark is single-threaded.
	vtEnv := append(os.Environ(), "GOMAXPROCS=1")
	run := func(isVT bool, file string) (time.Duration, error) {
		if isVT {
			return wall(c.vtArgv(file), vtEnv)
		}
		return wall(c.ghosttyArgv(file), nil)
	}

	load0, err := loadAvg()
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "load before: %.2f\n", load0)

	all := append([]string{empty}, c.files...)
	times := map[[2]int][]time.Duration{} // [file, side] side 0 = vt, 1 = ghostty
	for r := 0; r < c.rounds; r++ {
		for i, file := range all {
			order := []bool{true, false}
			if (r+i)%2 == 1 {
				order = []bool{false, true}
			}
			for _, isVT := range order {
				d, err := run(isVT, file)
				if err != nil {
					return err
				}
				side := 1
				if isVT {
					side = 0
				}
				times[[2]int{i, side}] = append(times[[2]int{i, side}], d)
			}
		}
	}
	load1, err := loadAvg()
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "load after:  %.2f\n", load1)
	if load0 > c.maxLoad || load1 > c.maxLoad {
		return fmt.Errorf("series discarded: load %.2f -> %.2f exceeds %.1f", load0, load1, c.maxLoad)
	}

	baseVT := summarize(times[[2]int{0, 0}]).Median
	baseGH := summarize(times[[2]int{0, 1}]).Median
	fmt.Fprintf(out, "baseline (empty file) median: vt %v  ghostty %v\n\n", baseVT, baseGH)
	fmt.Fprintf(out, "%-28s %10s  %-26s  %-26s %7s %9s\n", "input", "MiB", "vt min/med/max (ms)", "ghostty min/med/max (ms)", "vt/gh", "net vt/gh")
	for i, file := range c.files {
		st, err := os.Stat(file)
		if err != nil {
			return err
		}
		v := summarize(times[[2]int{i + 1, 0}])
		g := summarize(times[[2]int{i + 1, 1}])
		raw := ratio(float64(v.Median), float64(g.Median), 7)
		net := ratio(float64(v.Median-baseVT), float64(g.Median-baseGH), 9)
		fmt.Fprintf(out, "%-28s %10.1f  %-26s  %-26s %s %s\n", shortName(file), float64(st.Size())/(1<<20), spread(v), spread(g), raw, net)
	}
	return nil
}

func spread(s summary) string {
	ms := func(d time.Duration) float64 { return float64(d) / 1e6 }
	return fmt.Sprintf("%.1f/%.1f/%.1f", ms(s.Min), ms(s.Median), ms(s.Max))
}

func shortName(p string) string {
	if i := strings.LastIndexByte(p, '/'); i >= 0 {
		return p[i+1:]
	}
	return p
}
