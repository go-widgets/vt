package vt

import (
	"strings"
	"testing"
)

// TestUTF8MaximalSubparts pins the decoder to Unicode 15 section 3.9, table
// 3-7 ("U+FFFD substitution of maximal subparts"): a byte that cannot continue
// the sequence ends it with one U+FFFD and is read afresh. It is also what
// ghostty's UTF-8 decoder does: E0 80 80 is three U+FFFD, not one.
func TestUTF8MaximalSubparts(t *testing.T) {
	for _, c := range []struct {
		name, in string
		want     string
	}{
		{"overlong E0 80 80", "\xe0\x80\x80", "\ufffd\ufffd\ufffd"},
		{"E0 9F", "\xe0\x9f\x80", "\ufffd\ufffd\ufffd"},
		{"E0 A0 80 is valid", "\xe0\xa0\x80", "\u0800"},
		{"surrogate ED A0 80", "\xed\xa0\x80", "\ufffd\ufffd\ufffd"},
		{"ED 9F BF is valid", "\xed\x9f\xbf", "\ud7ff"},
		{"overlong F0 80 80 80", "\xf0\x80\x80\x80", "\ufffd\ufffd\ufffd\ufffd"},
		{"F0 90 80 80 is valid", "\xf0\x90\x80\x80", "\U00010000"},
		{"beyond F4 8F", "\xf4\x90\x80\x80", "\ufffd\ufffd\ufffd\ufffd"},
		{"F4 8F BF BF is valid", "\xf4\x8f\xbf\xbf", "\U0010ffff"},
		{"F5 never starts", "\xf5\x80", "\ufffd\ufffd"},
		{"C0 and C1 never start", "\xc0\xc1\x80", "\ufffd\ufffd\ufffd"},
		{"truncated 3-byte then ASCII", "\xe2\x82A", "\ufffdA"},
		{"truncated 4-byte then lead", "\xf0\x9f\x98\xc3\xa9", "\ufffd\u00e9"},
	} {
		tm := New(10, 1)
		tm.WriteString(c.in)
		got := strings.TrimRight(screen(tm), "\n ")
		if got != c.want {
			t.Errorf("%s: %+q, want %+q", c.name, got, c.want)
		}
	}
}

// Found by replaying the ghostty corpus at 1x1: a wide character on a
// one-column screen without autowrap left the cursor at column -1, and the
// next print indexed row[-1].
func TestWideOnOneColumnNoWrap(t *testing.T) {
	tm := New(1, 1)
	tm.WriteString("\x1b[?7l\u4e16B")
	if x, _, _ := tm.Cursor(); x != 0 {
		t.Fatalf("cursor column %d", x)
	}
	if got := strings.TrimRight(screen(tm), "\n "); got != "B" {
		t.Fatalf("%+q", got)
	}
}

// A character split across Writes is still decoded.
func TestUTF8SplitRanges(t *testing.T) {
	tm := New(10, 1)
	tm.Write([]byte{0xe0})
	tm.Write([]byte{0xa0})
	tm.Write([]byte{0x80})
	if got := strings.TrimRight(screen(tm), "\n "); got != "\u0800" {
		t.Fatalf("%+q", got)
	}
}
