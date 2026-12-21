package main

import "testing"

func TestRatio(t *testing.T) {
	for _, c := range []struct {
		num, den float64
		width    int
		want     string
	}{
		{6, 2, 7, "   3.00"},
		{1, 3, 9, "     0.33"},
		{0, 5, 7, "   0.00"},
		{5, 0, 9, "      n/a"},  // net ghostty at its baseline: no +Inf
		{5, -1, 7, "    n/a"},   // net ghostty below its baseline: noise
		{-1, 5, 9, "      n/a"}, // net vt below its baseline: noise
		{0, 0, 7, "    n/a"},    // no NaN
	} {
		if got := ratio(c.num, c.den, c.width); got != c.want {
			t.Errorf("ratio(%v, %v, %d) = %q, want %q", c.num, c.den, c.width, got, c.want)
		}
	}
}
