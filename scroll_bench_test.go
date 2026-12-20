package vt

import (
	"strings"
	"testing"
)

// benchScroll scrolls the region set by margins 100 times per operation, the
// damage cleared before each operation. Each scroll also moves the cursor and
// prints one character. The view starts back lines in history; a view in history
// moves further back with each line pushed, up to the history's limit.
func benchScroll(b *testing.B, margins, bottom string, back int) {
	tm := New(80, 24)
	tm.WriteString(strings.Repeat("line of text\r\n", 200))
	tm.WriteString(margins)
	scrolls := []byte(strings.Repeat(bottom+"\n", 100))
	if back > 0 && tm.ScrollView(back) != back {
		b.Fatal("setup: not enough history")
	}
	b.ReportAllocs()
	for b.Loop() {
		tm.ClearDamage()
		tm.Write(scrolls)
	}
}

func BenchmarkScrollRows2Live(b *testing.B)    { benchScroll(b, "\x1b[1;2r", "\x1b[2;1Hx", 0) }
func BenchmarkScrollRows2Viewed(b *testing.B)  { benchScroll(b, "\x1b[1;2r", "\x1b[2;1Hx", 5) }
func BenchmarkScrollRows23Live(b *testing.B)   { benchScroll(b, "\x1b[1;23r", "\x1b[23;1Hx", 0) }
func BenchmarkScrollRows23Viewed(b *testing.B) { benchScroll(b, "\x1b[1;23r", "\x1b[23;1Hx", 5) }
func BenchmarkScrollScreenLive(b *testing.B)   { benchScroll(b, "", "\x1b[24;1Hx", 0) }
func BenchmarkScrollScreenViewed(b *testing.B) { benchScroll(b, "", "\x1b[24;1Hx", 5) }
