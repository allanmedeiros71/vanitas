package safe

import (
	"math/rand"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestText(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, in, want string }{
		{"escape sequence", "a\x1b]0;x\x07b", `a\x1b]0;x\x07b`},
		{"newline", "line one\nline two", "line one↵line two"},
		{"tab", "\t", "    "},
		{"del", "\x7f", `\x7f`},
		{"c1", "\u009b", `\u009b`},
		{"c1 first", "\u0080", `\u0080`},
		{"c1 last", "\u009f", `\u009f`},
		{"nbsp stays", " ", " "},
		{"invalid byte", "a\xffb", `a\xffb`},
		{"cr", "a\rb", `a\x0db`},
		{"nul", "\x00", `\x00`},
		{"0x1f", "\x1f", `\x1f`},
		{"space stays", " ~", " ~"},
		{"wide", "日本語", "日本語"},
		{"emoji", "ok 😀", "ok 😀"},
		{"empty", "", ""},
	} {
		if got := Text(tc.in); got != tc.want {
			t.Errorf("%s: Text(%q) = %q, want %q", tc.name, tc.in, got, tc.want)
		}
	}
}

func TestMultiline(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ in, want string }{
		{"a\r\nb\x1bc", "a\nb\\x1bc"},
		{"a\nb", "a\nb"},
		{"a\rb", `a\x0db`},
		{"a\r", `a\x0d`},
		{"a\tb", "a    b"},
		{"\xff", `\xff`},
	} {
		if got := Multiline(tc.in); got != tc.want {
			t.Errorf("Multiline(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestUnchangedInputIsReturnedAsIs(t *testing.T) {
	s := "plain 日本語 text"
	if testing.AllocsPerRun(10, func() { _ = Text(s) }) != 0 {
		t.Error("Text allocates for a string that needs no change")
	}
	if testing.AllocsPerRun(10, func() { _ = Multiline("a\nb") }) != 0 {
		t.Error("Multiline allocates for a string that needs no change")
	}
}

func TestTextOutputHasNoControls(t *testing.T) {
	t.Parallel()
	rng := rand.New(rand.NewSource(1)) //nolint:gosec // fixed seed, test data only
	for range 1000 {
		b := make([]byte, rng.Intn(40))
		for i := range b {
			b[i] = byte(rng.Intn(256))
		}
		for _, out := range []string{Text(string(b)), Multiline(string(b))} {
			if !utf8.ValidString(out) {
				t.Fatalf("invalid UTF-8 output for %q", b)
			}
			for _, r := range out {
				if (r < 0x20 && r != '\n') || r == 0x7f || (r >= 0x80 && r <= 0x9f) {
					t.Fatalf("control %U in output %q for input %q", r, out, b)
				}
			}
		}
		if strings.ContainsRune(Text(string(b)), '\n') {
			t.Fatalf("Text kept a newline for %q", b)
		}
	}
}
