package main

import "fmt"

// ratio formats num/den right-aligned in width columns with two decimals. A
// net figure at or below its empty-file baseline is noise, not a cost, so a
// denominator <= 0 or a negative numerator prints "n/a" rather than +Inf, NaN
// or a negative ratio that would read as a result.
func ratio(num, den float64, width int) string {
	if den <= 0 || num < 0 {
		return fmt.Sprintf("%*s", width, "n/a")
	}
	return fmt.Sprintf("%*.2f", width, num/den)
}
