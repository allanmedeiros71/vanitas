package fuzzy

import (
	"reflect"
	"testing"
)

func TestMatch(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		s, pat  string
		want    []int
		wantOK  bool
		wantLen int
	}{
		{"subsequence", "order_items", "ordit", []int{0, 1, 2, 6, 7}, true, 8},
		{"no match", "orders", "ordit", nil, false, 0},
		{"case insensitive", "Users", "us", []int{0, 1}, true, 2},
		{"pattern upper", "users", "US", []int{0, 1}, true, 2},
		{"empty pattern", "abc", "", nil, true, 0},
		{"leftmost greedy", "aab", "ab", []int{0, 2}, true, 3},
		{"multibyte runes", "çãoab", "ab", []int{3, 4}, true, 2},
		{"pattern longer", "ab", "abc", nil, false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, ok := Match(tc.s, []rune(tc.pat))
			if ok != tc.wantOK || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("Match(%q, %q) = %v, %v; want %v, %v", tc.s, tc.pat, got, ok, tc.want, tc.wantOK)
			}
			if sp := Span(got); sp != tc.wantLen {
				t.Errorf("Span = %d, want %d", sp, tc.wantLen)
			}
		})
	}
}

func TestSpan(t *testing.T) {
	t.Parallel()
	if got := Span([]int{0, 1, 2, 6, 7}); got != 8 {
		t.Errorf("Span = %d, want 8", got)
	}
	if got := Span(nil); got != 0 {
		t.Errorf("Span(nil) = %d, want 0", got)
	}
	if got := Span([]int{4}); got != 1 {
		t.Errorf("Span single = %d, want 1", got)
	}
}
