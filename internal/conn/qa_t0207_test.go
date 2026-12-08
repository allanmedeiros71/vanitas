package conn

import (
	"strings"
	"testing"
)

// A URL that net/url rejects makes url.Error echo the whole input; the password must not appear.
func TestParseTargetInvalidEscapeNoLeak(t *testing.T) {
	t.Parallel()
	for _, in := range []string{
		"postgres://u:topsecret@h%zz/d",
		"mysql://u:topsecret@%zz:3306/d",
	} {
		_, err := ParseTarget(in)
		if err == nil {
			t.Fatalf("ParseTarget(%q) gave no error", in)
		}
		if strings.Contains(err.Error(), "topsecret") {
			t.Errorf("ParseTarget(%q) error leaks the password: %v", in, err)
		}
	}
}
