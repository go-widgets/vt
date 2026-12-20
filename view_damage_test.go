package vt

import (
	"math/rand"
	"testing"
)

// An oracle that shares nothing with the damage code: what the host DRAWS is
// ViewCell, so every ViewCell that differs after a write must lie inside the
// reported damage. The cell-by-cell reference of damage_test.go reads the live
// screen and the same fill/markRows paths as the code it checks, so it cannot see
// a view that moved over unchanged live rows.

func snapView(tm *Term) [][]Cell {
	g := make([][]Cell, tm.Rows())
	for y := range g {
		g[y] = make([]Cell, tm.Cols())
		for x := range g[y] {
			g[y][x] = tm.ViewCell(y, x)
		}
	}
	return g
}

// writeChecked writes chunk and fails if a drawn cell changed outside the damage.
func writeChecked(t *testing.T, tm *Term, chunk string, what string) {
	t.Helper()
	tm.ClearDamage()
	before := snapView(tm)
	tm.WriteString(chunk)
	after := snapView(tm)
	if len(before) != len(after) || (len(before) > 0 && len(before[0]) != len(after[0])) {
		return // a resize: the host redraws everything it has
	}
	full := tm.Damage() == DamageFull
	for y := range after {
		x0, x1 := tm.DirtySpan(y)
		for x := range after[y] {
			if before[y][x] != after[y][x] && !full && (x < x0 || x >= x1) {
				t.Fatalf("%s: view cell (%d,%d) changed %v -> %v outside the damage (%v, span %d..%d)",
					what, y, x, before[y][x], after[y][x], tm.Damage(), x0, x1)
			}
		}
	}
}

func TestScrolledBackViewIsDamagedByAnyScroll(t *testing.T) {
	for _, c := range []struct {
		name, setup string
		limit, view int
		last        string
	}{
		{"partial region of blanks, no eviction", "h1\r\nh2\r\nh3\r\nh4\r\nh5\r\nh6\x1b[1;1H\x1b[K\x1b[2;1H\x1b[K\x1b[1;2r", 100, 1, "\x1b[2S"},
		{"whole screen, eviction", "h1\r\nh2\r\nh3\r\nh4\r\nh5\r\nh6\x1b[2J", 2, 2, "\x1b[2S"},
		{"partial region, eviction", "h1\r\nh2\r\nh3\r\nh4\r\nh5\r\nh6\x1b[2J\x1b[1;2r", 2, 2, "\x1b[2S"},
		{"partial region, eviction, line feed", "h1\r\nh2\r\nh3\r\nh4\r\nh5\r\nh6\x1b[2J\x1b[1;2r\x1b[2;1H", 2, 2, "\n\n"},
		{"partial region of text", "h1\r\nh2\r\nh3\r\nh4\r\nh5\r\nh6\x1b[1;3r", 100, 2, "\x1b[3S"},
	} {
		tm := New(4, 4)
		tm.SetScrollbackLimit(c.limit)
		tm.WriteString(c.setup)
		tm.ScrollView(c.view)
		writeChecked(t, tm, c.last, c.name)
		// and the same through a resize
		tm2 := New(4, 4)
		tm2.SetScrollbackLimit(c.limit)
		tm2.WriteString(c.setup)
		tm2.Resize(5, 4)
		tm2.ScrollView(c.view)
		writeChecked(t, tm2, c.last, c.name+" after a resize")
	}
}

// vocabulary of fragments for the generated streams: text, scrolls inside and
// outside margins, erases, resets of the margins, line feeds.
var viewFrags = []string{
	"a", "bc", "\r\n", "\r\n", "\n", "\x1b[K", "\x1b[2K", "\x1b[J", "\x1b[2J", "\x1b[H", "\x1b[2;1H", "\x1b[3;2H",
	"\x1b[S", "\x1b[2S", "\x1b[3S", "\x1b[T", "\x1b[2T", "\x1b[L", "\x1b[M", "\x1b[2M", "\x1b[P", "\x1b[@",
	"\x1b[1;2r", "\x1b[1;3r", "\x1b[2;3r", "\x1b[r", "\x1bM", "\x1bD", "\x1b[3J", "\x1b[?1049h", "\x1b[?1049l",
	"\x1b[1m", "\x1b[0m", "\x1b[7m",
}

func runViewStream(t *testing.T, seed int64, n int) {
	rng := rand.New(rand.NewSource(seed))
	tm := New(4+rng.Intn(3), 4+rng.Intn(3))
	tm.SetScrollbackLimit(rng.Intn(6))
	for i := 0; i < n; i++ {
		switch rng.Intn(8) {
		case 0:
			tm.ScrollView(rng.Intn(5) - 1)
		case 1:
			tm.Resize(3+rng.Intn(5), 3+rng.Intn(5))
		case 2:
			tm.SetScrollbackLimit(rng.Intn(6))
		default:
			var s string
			for j := rng.Intn(4); j >= 0; j-- {
				s += viewFrags[rng.Intn(len(viewFrags))]
			}
			writeChecked(t, tm, s, s)
		}
	}
}

func TestViewDamageOnGeneratedStreams(t *testing.T) {
	for seed := int64(0); seed < 3000; seed++ {
		runViewStream(t, seed, 40)
	}
}

func FuzzViewDamage(f *testing.F) {
	for _, s := range []int64{1, 7, 99} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, seed int64) { runViewStream(t, seed, 60) })
}
