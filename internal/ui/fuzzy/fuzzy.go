// Package fuzzy matches a pattern as a case-insensitive subsequence.
package fuzzy

import "unicode"

// Match reports whether pattern is a case-insensitive subsequence of s (leftmost greedy) and
// returns the rune indexes of the matched runes in s. An empty pattern matches with nil.
func Match(s string, pattern []rune) (positions []int, ok bool) {
	if len(pattern) == 0 {
		return nil, true
	}
	positions = make([]int, 0, len(pattern))
	p := 0
	i := 0
	for _, r := range s {
		if unicode.ToLower(r) == unicode.ToLower(pattern[p]) {
			positions = append(positions, i)
			p++
			if p == len(pattern) {
				return positions, true
			}
		}
		i++
	}
	return nil, false
}

// Span is last-first+1 of positions (0 for none): a smaller span is a tighter match.
func Span(positions []int) int {
	if len(positions) == 0 {
		return 0
	}
	return positions[len(positions)-1] - positions[0] + 1
}
