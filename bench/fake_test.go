package main

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
)

// TestMain lets the test binary stand in for the programs vtbench runs: with
// VTBENCH_FAKE set it behaves as a fake vt, ghostty-bench or time(1) and
// exits, instead of running the tests.
//
//	log   appends "vt" or "gh" to $VTBENCH_LOG (vt = first argument "stream")
//	time  acts as `time -l prog args...`: prints "N instructions retired" on
//	      stderr, N = 1000 + 3*size for vt, 500 + size for ghostty, where size
//	      is that of the --data file; $VTBENCH_FAIL=1 exits 3,
//	      $VTBENCH_NOLINE=1 prints nothing
func TestMain(m *testing.M) {
	switch os.Getenv("VTBENCH_FAKE") {
	case "":
		os.Exit(m.Run())
	case "log":
		f, err := os.OpenFile(os.Getenv("VTBENCH_LOG"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err != nil {
			os.Exit(2)
		}
		kind := "gh"
		if len(os.Args) > 1 && os.Args[1] == "stream" {
			kind = "vt"
		}
		fmt.Fprintln(f, kind)
		f.Close()
		os.Exit(0)
	case "time":
		args := os.Args[1:] // -l prog args...
		isVT := len(args) > 2 && args[2] == "stream"
		switch os.Getenv("VTBENCH_FAIL") {
		case "1":
			os.Exit(3)
		case "vt":
			if isVT {
				os.Exit(3)
			}
		case "gh":
			if !isVT {
				os.Exit(3)
			}
		}
		if os.Getenv("VTBENCH_NOLINE") == "1" {
			os.Exit(0)
		}
		var size int64
		for i, a := range args {
			file := ""
			if a == "--data" && i+1 < len(args) {
				file = args[i+1]
			} else if v, ok := strings.CutPrefix(a, "--data="); ok {
				file = v
			}
			if file != "" {
				st, err := os.Stat(file)
				if err != nil {
					os.Exit(4)
				}
				size = st.Size()
			}
		}
		n := 500 + size
		if isVT {
			n = 1000 + 3*size
		}
		fmt.Fprintf(os.Stderr, "  %d  instructions retired\n", n)
		os.Exit(0)
	}
	os.Exit(5)
}

// fake makes the children of this test run as the given fake, and returns the
// test binary's path.
func fake(t *testing.T, mode string) string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("VTBENCH_FAKE", mode)
	// the parent's own run is not a fake: only children read the variable
	return exe
}

var errSentinel = errors.New("sentinel")

// noPanic reports a panic of f as a failed assertion, so that a guard removed
// from the code under test is a wrong answer, not luck.
func noPanic(t *testing.T, what string, f func()) {
	t.Helper()
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("%s panicked: %v", what, r)
		}
	}()
	f()
}
