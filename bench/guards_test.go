package main

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime/pprof"
	"strings"
	"testing"
	"time"
)

func exec2(args ...string) (string, error) {
	var out bytes.Buffer
	c := RootCmd()
	c.SetOut(&out)
	c.SetErr(&out)
	c.SetArgs(args)
	err := c.Execute()
	return out.String(), err
}

func TestStreamFileCountsEveryByte(t *testing.T) {
	for _, size := range []int{0, 1, chunk - 1, chunk, chunk + 1, 3*chunk + 5} {
		p := filepath.Join(t.TempDir(), "f")
		if err := os.WriteFile(p, bytes.Repeat([]byte("a"), size), 0o644); err != nil {
			t.Fatal(err)
		}
		_, st, err := streamFile(p, 80, 24, 0)
		if err != nil || st.Bytes != int64(size) {
			t.Errorf("size %d: bytes %d, err %v", size, st.Bytes, err)
		}
	}
}

func TestStreamFileErrors(t *testing.T) {
	_, st, err := streamFile(filepath.Join(t.TempDir(), "missing"), 80, 24, 0)
	if !errors.Is(err, fs.ErrNotExist) || st != (streamStats{}) {
		t.Errorf("missing: %v %+v", err, st)
	}
	// a directory opens but cannot be read: the read error must come out
	_, _, err = streamFile(t.TempDir(), 80, 24, 0)
	if err == nil || errors.Is(err, io.EOF) || strings.Contains(err.Error(), "no end of file") {
		t.Errorf("directory: %v", err)
	}
}

func TestStreamFileSeams(t *testing.T) {
	path := filepath.Join(t.TempDir(), "big.vt")
	if err := os.WriteFile(path, bytes.Repeat([]byte("a"), 3*chunk+5), 0o644); err != nil {
		t.Fatal(err)
	}
	old := fileSize
	defer func() { fileSize = old }()

	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if n, err := fileSize(f); err != nil || n != 3*chunk+5 {
		t.Errorf("size: %d %v", n, err)
	}
	f.Close()
	noPanic(t, "fileSize of a closed file", func() {
		if n, err := fileSize(f); err == nil || n != 0 {
			t.Errorf("closed file: %d %v", n, err)
		}
	})

	fileSize = func(*os.File) (int64, error) { return 0, errSentinel }
	if _, _, err := streamFile(path, 80, 24, 0); !errors.Is(err, errSentinel) {
		t.Errorf("stat error: %v", err)
	}
	// a size that bounds the loop below the file's: the end is never seen
	fileSize = func(*os.File) (int64, error) { return 0, nil }
	_, st, err := streamFile(path, 80, 24, 0)
	if err == nil || !strings.Contains(err.Error(), "no end of file") || st.Bytes != 2*chunk {
		t.Errorf("unbounded: %d bytes, %v", st.Bytes, err)
	}
}

func TestStreamCmdErrors(t *testing.T) {
	out, err := exec2("stream", "--data", filepath.Join(t.TempDir(), "missing"))
	if !errors.Is(err, fs.ErrNotExist) || strings.Contains(out, "bytes=") {
		t.Errorf("missing data: err %v out %q", err, out)
	}
	path, _ := writeInput(t, "plain.vt", 10)
	if err := pprof.StartCPUProfile(io.Discard); err != nil {
		t.Fatal(err)
	}
	defer pprof.StopCPUProfile()
	pf := filepath.Join(t.TempDir(), "cpu.prof")
	_, err = exec2("stream", "--data", path, "--cpuprofile", pf)
	if err == nil || !strings.Contains(err.Error(), "already in use") {
		t.Errorf("busy profiler: %v", err)
	}
}

type failCloser struct {
	bytes.Buffer
	werr, cerr error
}

func (f *failCloser) Write(p []byte) (int, error) {
	if f.werr != nil {
		return 0, f.werr
	}
	return f.Buffer.Write(p)
}
func (f *failCloser) Close() error { return f.cerr }

func TestGenToErrors(t *testing.T) {
	// a guard that does not stop the generator is a wrong answer after the
	// timeout, never a test that does not end
	oldTimeout := genTimeout
	defer func() { genTimeout = oldTimeout }()
	genTimeout = 5 * time.Second
	var ok failCloser
	if err := genTo([]string{"/usr/bin/yes", "abc"}, 9, &ok); err != nil || ok.String() != "abc\nabc\na" {
		t.Errorf("ok: %q %v", ok.String(), err)
	}
	if err := genTo([]string{"/usr/bin/yes"}, 100, &failCloser{cerr: errSentinel}); !errors.Is(err, errSentinel) {
		t.Errorf("close error: %v", err)
	}
	if err := genTo([]string{"/usr/bin/yes"}, 100, &failCloser{werr: errSentinel}); !errors.Is(err, errSentinel) {
		t.Errorf("write error: %v", err)
	}
	err := genTo([]string{"/nonexistent-gen"}, 10, &failCloser{})
	if !errors.Is(err, fs.ErrNotExist) || !strings.Contains(err.Error(), "generator gave 0 of 10") {
		t.Errorf("missing generator: %v", err)
	}
	err = genTo([]string{"/usr/bin/true"}, 10, &failCloser{})
	if err == nil || !strings.Contains(err.Error(), "generator gave 0 of 10") {
		t.Errorf("short generator: %v", err)
	}
	// an unwritable output is the create error itself, not a later one
	err = genFile([]string{"/usr/bin/yes"}, 10, filepath.Join(t.TempDir(), "no", "dir", "x"))
	if !errors.Is(err, fs.ErrNotExist) || strings.Contains(err.Error(), "generator gave") {
		t.Errorf("unwritable output: %v", err)
	}
}

func TestParseLoadErrors(t *testing.T) {
	for _, bad := range []string{"", "up 1 day: 3.5", "load average: x y z", "load averages:"} {
		noPanic(t, "parseLoad", func() {
			_, err := parseLoad(bad)
			if err == nil || !strings.Contains(err.Error(), "no load average") {
				t.Errorf("parseLoad(%q): %v", bad, err)
			}
		})
	}
	if v, err := parseLoad("load average: 7"); err != nil || v != 7 {
		t.Errorf("integer load: %v %v", v, err)
	}
}

func TestLoadAvg1(t *testing.T) {
	old := uptimeBin
	defer func() { uptimeBin = old }()
	uptimeBin = filepath.Join(t.TempDir(), "no-uptime")
	if _, err := loadAvg1(); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("missing uptime: %v", err)
	}
	uptimeBin = old
	if v, err := loadAvg1(); err != nil || v < 0 {
		t.Errorf("uptime: %v %v", v, err)
	}
}

func TestSummarizeEmptyIsNotAPanic(t *testing.T) {
	noPanic(t, "summarize(nil)", func() {
		if got := summarize(nil); got != (summary{}) {
			t.Errorf("empty: %+v", got)
		}
	})
}

func TestShortName(t *testing.T) {
	for in, want := range map[string]string{"a/b/c.vt": "c.vt", "plain": "plain", "/x": "x", "": ""} {
		if got := shortName(in); got != want {
			t.Errorf("shortName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRunRefusesWithoutData(t *testing.T) {
	// --self is a stub so that a run that is wrongly allowed ends at once
	if out, err := exec2("run", "--ghostty-bench", "/usr/bin/true", "--self", "/usr/bin/true", "--rounds", "1", "--max-load", "1e9"); err == nil {
		t.Errorf("run without --data succeeded: %q", out)
	}
	if out, err := exec2("count", "--ghostty-bench", "/usr/bin/true", "--self", "/usr/bin/true"); err == nil {
		t.Errorf("count without --data succeeded: %q", out)
	}
	if out, err := exec2("count", "--ghostty-bench", "/usr/bin/true", "--self", "/usr/bin/true", "--data", "x", "--runs", "0"); err == nil {
		t.Errorf("count with --runs 0 succeeded: %q", out)
	}
}

func stubLoad(t *testing.T, fn func() (float64, error)) {
	t.Helper()
	old := loadAvg
	t.Cleanup(func() { loadAvg = old })
	loadAvg = fn
}

func TestCompareErrors(t *testing.T) {
	path, _ := writeInput(t, "plain.vt", 5)
	base := cfg{ghostty: "/usr/bin/true", self: "/usr/bin/true", files: []string{path}, rounds: 1, cols: 80, rows: 24, maxLoad: 1e9}

	// only the first reading fails: the guard after it is what reports it
	first := 0
	stubLoad(t, func() (float64, error) {
		first++
		if first == 1 {
			return 0, errSentinel
		}
		return 1, nil
	})
	if err := compare(io.Discard, base); !errors.Is(err, errSentinel) {
		t.Errorf("first load: %v", err)
	}
	calls := 0
	stubLoad(t, func() (float64, error) {
		calls++
		if calls == 2 {
			return 0, errSentinel
		}
		return 1, nil
	})
	if err := compare(io.Discard, base); !errors.Is(err, errSentinel) {
		t.Errorf("second load: %v", err)
	}
	stubLoad(t, func() (float64, error) { return 1, nil })

	missing := base
	missing.files = []string{filepath.Join(t.TempDir(), "missing")}
	noPanic(t, "compare with a missing input", func() {
		if err := compare(io.Discard, missing); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("missing input: %v", err)
		}
	})

	t.Setenv("TMPDIR", filepath.Join(t.TempDir(), "no-tmp"))
	noPanic(t, "compare without a temp dir", func() {
		if err := compare(io.Discard, base); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("temp dir: %v", err)
		}
	})
}

// Each side must run its own program: the order alternates, the counts of
// vt and ghostty runs must stay equal to rounds x (files + the empty file).
func TestCompareRunsEachSide(t *testing.T) {
	stubLoad(t, func() (float64, error) { return 1, nil })
	path, _ := writeInput(t, "plain.vt", 5)
	log := filepath.Join(t.TempDir(), "log")
	t.Setenv("VTBENCH_LOG", log)
	exe := fake(t, "log")
	var out bytes.Buffer
	if err := compare(&out, cfg{ghostty: exe, self: exe, files: []string{path}, rounds: 3, cols: 80, rows: 24, maxLoad: 1e9}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Fields(string(b))
	var vt, gh int
	for _, l := range lines {
		switch l {
		case "vt":
			vt++
		case "gh":
			gh++
		}
	}
	if vt != 6 || gh != 6 {
		t.Errorf("vt runs %d, ghostty runs %d, want 6 and 6", vt, gh)
	}
}

func TestSelfPath(t *testing.T) {
	if got, err := selfPath("/x/y"); got != "/x/y" || err != nil {
		t.Errorf("given: %q %v", got, err)
	}
	old := executable
	defer func() { executable = old }()
	executable = func() (string, error) { return "", errSentinel }
	if _, err := selfPath(""); !errors.Is(err, errSentinel) {
		t.Errorf("executable error: %v", err)
	}
	executable = func() (string, error) { return "/me", nil }
	if got, err := selfPath(""); got != "/me" || err != nil {
		t.Errorf("default: %q %v", got, err)
	}
	// both commands refuse when they cannot find themselves
	executable = func() (string, error) { return "", errSentinel }
	if _, err := exec2("run", "--ghostty-bench", "g", "--data", "d"); !errors.Is(err, errSentinel) {
		t.Errorf("run: %v", err)
	}
	if _, err := exec2("count", "--ghostty-bench", "g", "--data", "d"); !errors.Is(err, errSentinel) {
		t.Errorf("count: %v", err)
	}
}

func TestSpreadFormat(t *testing.T) {
	got := spread(summary{1500 * time.Microsecond, 2 * time.Millisecond, 3 * time.Millisecond})
	if got != "1.5/2.0/3.0" {
		t.Errorf("spread = %q", got)
	}
}
