package safe

import "testing"

// QA: edge cases of the CR/LF handling and of escape runs that the dev's table does not cover.
func TestSafeEdgeCases(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		got  string
		want string
	}{
		{"text crlf", Text("a\r\nb"), `a\x0d↵b`},
		{"multiline double cr before lf", Multiline("a\r\r\nb"), "a\\x0d\nb"},
		{"multiline lf only", Multiline("\n\n"), "\n\n"},
		{"multiline tab and esc", Multiline("\t\x1b"), "    \\x1b"},
		{"text c1 then ascii", Text("\u0085x"), `\u0085x`},
		{"invalid truncated multibyte", Text("\xe6\x97"), `\xe6\x97`},
		{"valid U+FFFD unchanged", Text("�"), "�"},
	} {
		if tc.got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, tc.got, tc.want)
		}
	}
}
