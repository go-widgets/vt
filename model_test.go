package vt

import (
	"fmt"
	"math/rand/v2"
	"testing"
)

// The content oracle. The damage oracle sees a cell that changed outside its
// span, not a cell that changed wrongly inside it: a DCH that blanked a moved
// character passed it. Here a one-row model applies each edit the naive way
// (shift, overwrite, blank) and then blanks every wide half left alone, and
// the row must match it cell for cell. Every printed character is a distinct
// rune, so a stale copy of a wide half cannot pass for the live one.

type mcell struct {
	r    rune  // 0 is a blank cell
	half uint8 // 0 narrow, 1 wide head, 2 wide tail
}

type model []mcell

func (m model) shiftRight(x, n int) {
	copy(m[x+n:], m[x:len(m)-n])
	clear(m[x : x+n])
}

func (m model) shiftLeft(x, n int) {
	copy(m[x:], m[x+n:])
	clear(m[len(m)-n:])
}

// unpair blanks every head without its tail and every tail without its head.
func (m model) unpair() {
	alone := func(x int) bool {
		switch m[x].half {
		case 1:
			return x+1 >= len(m) || m[x+1] != mcell{m[x].r, 2}
		case 2:
			return x == 0 || m[x-1] != mcell{m[x].r, 1}
		}
		return false
	}
	for x := range m {
		if alone(x) {
			m[x] = mcell{}
		}
	}
}

func (m model) matches(tm *Term) (int, bool) {
	for x, w := range m {
		c := tm.Cell(0, x)
		switch {
		case w.r == 0 && (c.Wide != 0 || c.R != ' ' && c.R != 0):
			return x, false
		case w.r != 0 && c.Wide != w.half:
			return x, false
		case w.r != 0 && w.half != 2 && c.R != w.r:
			return x, false
		}
	}
	return 0, true
}

// TestWideModel runs random edits on rows of 1 to 9 columns, autowrap off,
// each from a cursor placed with CUP, and checks every cell against the model
// and the damage against the cells that changed.
func TestWideModel(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	for range 20000 {
		cols := 1 + rng.IntN(9)
		tm := New(cols, 1)
		tm.WriteString("\x1b[?7l")
		tm.ClearDamage()
		m := make(model, cols)
		var steps []string
		for id := 1; id <= 40; id++ {
			x, n := rng.IntN(cols), 1+rng.IntN(3)
			seq := fmt.Sprintf("\x1b[1;%dH", x+1)
			switch rng.IntN(6) {
			case 0: // print, IRM on or off
				w := 1 + rng.IntN(2)
				r := rune(0x100 + id) // Latin Extended-A, one column
				if w == 2 {
					r = rune(0x4e00 + id) // CJK, two columns
				}
				insert := rng.IntN(2) == 0
				seq += map[bool]string{true: "\x1b[4h", false: "\x1b[4l"}[insert] + string(r)
				// a character with no room is dropped (autowrap is off), but
				// on a one-column screen a wide character leaves a blank cell
				// (Ghostty, Terminal.print)
				px := x
				if px+w <= cols {
					if insert {
						m.shiftRight(px, w)
					}
					m[px] = mcell{r, uint8(w - 1)}
					if w == 2 {
						m[px+1] = mcell{r, 2}
					}
				} else if cols == 1 {
					m[0] = mcell{}
				}
			case 1: // ICH
				seq += fmt.Sprintf("\x1b[%d@", n)
				m.shiftRight(x, min(n, cols-x))
			case 2: // DCH
				seq += fmt.Sprintf("\x1b[%dP", n)
				m.shiftLeft(x, min(n, cols-x))
			case 3: // ECH
				seq += fmt.Sprintf("\x1b[%dX", n)
				clear(m[x:min(x+n, cols)])
			default: // EL 0, 1, 2
				k := rng.IntN(3)
				seq += fmt.Sprintf("\x1b[%dK", k)
				clear(m[[]int{x, 0, 0}[k]:[]int{cols, x + 1, cols}[k]])
			}
			m.unpair()
			steps = append(steps, seq)
			checkDamage(t, tm, []byte(seq))
			if x, ok := m.matches(tm); !ok {
				t.Fatalf("%d columns, column %d is %+v, model %+v, after %q", cols, x, tm.Cell(0, x), m[x], steps)
			}
		}
	}
}
