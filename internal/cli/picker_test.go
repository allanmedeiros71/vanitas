package cli

import (
	"testing"

	"github.com/allanmedeiros71/vanitas/internal/app"
	"github.com/allanmedeiros71/vanitas/internal/config"
)

func TestPickerOpensOnlyWithoutATarget(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		sa   startArgs
		want bool
	}{
		{"no arguments", startArgs{}, true},
		{"a saved connection", startArgs{connection: "x"}, false},
		{"a target", startArgs{target: "./x.db"}, false},
	} {
		var opts app.Options
		openPickerIfBare(&opts, tc.sa)
		if opts.Start.Picker != tc.want {
			t.Errorf("%s: Picker = %v, want %v", tc.name, opts.Start.Picker, tc.want)
		}
	}
}

func TestPrepareWithATargetDoesNotOpenThePicker(t *testing.T) {
	t.Parallel()
	opts, closeLog, err := Prepare(config.PathsIn(t.TempDir()), []string{"./x.db"}, noEnv)
	if err != nil {
		t.Fatal(err)
	}
	closeLog()
	if opts.Start.Picker || opts.Start.Target == nil {
		t.Fatalf("start %+v", opts.Start)
	}
}
