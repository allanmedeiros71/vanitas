package clipboard

import (
	"errors"
	"testing"
)

type fake struct {
	err   error
	calls int
	last  string
}

func (f *fake) WriteAll(text string) error {
	f.calls++
	f.last = text
	return f.err
}

func TestCopy(t *testing.T) {
	t.Parallel()
	boom := errors.New("secret-system-error")
	for _, tc := range []struct {
		name      string
		fake      *fake
		ssh       bool
		nilSystem bool
		wantOSC   bool
		wantCalls int
	}{
		{"works", &fake{}, false, false, false, 1},
		{"writer fails", &fake{err: boom}, false, false, true, 1},
		{"ssh skips the system clipboard", &fake{}, true, false, true, 0},
		{"no system clipboard", &fake{}, false, true, true, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			c := Copier{System: tc.fake, SSH: tc.ssh}
			if tc.nilSystem {
				c.System = nil
			}
			if got := c.Copy("hello"); got != tc.wantOSC {
				t.Fatalf("Copy reported osc52 = %v, want %v", got, tc.wantOSC)
			}
			if tc.fake.calls != tc.wantCalls {
				t.Fatalf("writer called %d times, want %d", tc.fake.calls, tc.wantCalls)
			}
			if tc.wantCalls == 1 && tc.fake.last != "hello" {
				t.Fatalf("writer got %q", tc.fake.last)
			}
		})
	}
}

func TestFromEnv(t *testing.T) {
	t.Parallel()
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	if c := FromEnv(env(map[string]string{"SSH_TTY": "/dev/pts/1"})); !c.SSH || c.System == nil {
		t.Fatalf("over SSH: %+v", c)
	}
	if c := FromEnv(env(nil)); c.SSH || c.System == nil {
		t.Fatalf("local: %+v", c)
	}
}
