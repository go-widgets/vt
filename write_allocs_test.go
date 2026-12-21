package vt

import (
	"strings"
	"testing"
)

// TestWriteStreamAllocs backs the README claim that vt allocates nothing per
// fed byte: once the screen exists, feeding the kinds of input the Ghostty
// comparison uses (plain ASCII lines, 2-, 3- and 4-byte UTF-8 with a combining
// mark, SGR styling) and scrolling through them allocates nothing, with
// scrollback off as in the benchmark.
func TestWriteStreamAllocs(t *testing.T) {
	var sb strings.Builder
	for i := 0; i < 40; i++ {
		sb.WriteString("plain ascii line of some forty or so chars\r\n")
		sb.WriteString("utf8 é ü 中文 字 😀 e\u0301 done\r\n")
		sb.WriteString("\x1b[1;31mbold red\x1b[0m \x1b[4;38;5;123mul\x1b[48;2;1;2;3mrgb\x1b[0m\r\n")
	}
	chunk := []byte(sb.String())
	tm := New(120, 80)
	tm.SetScrollbackLimit(0)
	tm.Write(chunk) // reach the steady state: the screen has scrolled
	if n := testing.AllocsPerRun(20, func() {
		tm.Write(chunk)
	}); n != 0 {
		t.Fatalf("Write of %d bytes: %v allocs, want 0", len(chunk), n)
	}
}
