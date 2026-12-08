package acceptance

import "testing"

func TestMaskPath(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ in, dir, sep, want string }{
		{`C:\tmp\x\seed.db`, `C:\tmp\x`, `\`, "$DIR/seed.db"},
		{"/tmp/x/seed.db", "/tmp/x", "/", "$DIR/seed.db"},
		{"in /tmp/x now", "/tmp/x", "/", "in $DIR now"},
	} {
		if got := maskPath(c.in, c.dir, c.sep); got != c.want {
			t.Errorf("maskPath(%q, %q, %q) = %q, want %q", c.in, c.dir, c.sep, got, c.want)
		}
	}
}
