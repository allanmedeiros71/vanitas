package cli

import (
	"os"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/allanmedeiros71/vanitas/internal/app"
	"github.com/allanmedeiros71/vanitas/internal/config"
)

func noEnv(string) string { return "" }

func envOf(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestPrepareTargets(t *testing.T) {
	t.Parallel()
	paths := config.PathsIn(t.TempDir())
	write(t, paths.Connections, "[[connection]]\nname = \"notes\"\ndriver = \"sqlite\"\npath = \"/tmp/n.db\"\nread_only = true\n")
	for _, tc := range []struct {
		name    string
		args    []string
		wantErr string
		driver  string
		cname   string
	}{
		{"saved", []string{"-c", "notes"}, "", "sqlite", "notes"},
		{"saved long flag", []string{"--connection", "notes"}, "", "sqlite", "notes"},
		{"file", []string{"./x.db"}, "", "sqlite", "./x.db"},
		{"url masks the name", []string{"postgres://app:pw1@h:5432/app"}, "", "postgres", "postgres://app:***@h:5432/app"},
		{"unknown saved", []string{"-c", "nope"}, `unknown connection "nope"`, "", ""},
		{"both", []string{"-c", "notes", "./x.db"}, "use either a target or -c, not both", "", ""},
		{"bad scheme", []string{"oracle://x"}, `unsupported URL scheme "oracle"`, "", ""},
		{"two targets", []string{"a.db", "b.db"}, "accepts at most 1 arg", "", ""},
		{"unknown flag", []string{"--nope"}, "unknown flag", "", ""},
		{"not a target", []string{"frobnicate"}, `unknown command "frobnicate"`, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			opts, closeLog, err := Prepare(paths, tc.args, noEnv)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("error %v, want %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			closeLog()
			tg := opts.Start.Target
			if tg == nil || tg.Conn.Driver != tc.driver || tg.Conn.Name != tc.cname {
				t.Fatalf("start target %+v", tg)
			}
			if opts.Store == nil || opts.Resolver.Secrets == nil {
				t.Fatal("store or resolver missing")
			}
		})
	}
}

func TestPrepareWithoutArgsOpensThePicker(t *testing.T) {
	t.Parallel()
	paths := config.PathsIn(t.TempDir())
	opts, closeLog, err := Prepare(paths, nil, noEnv)
	if err != nil {
		t.Fatal(err)
	}
	closeLog()
	if opts.Start.Target != nil || !opts.Start.Picker || opts.Store == nil {
		t.Fatalf("options %+v", opts.Start)
	}
	if entries, _ := os.ReadDir(paths.Dir); len(entries) != 0 {
		t.Fatalf("prepare created files: %v", entries)
	}
}

func TestPrepareSavedConnectionKeepsTheTemplates(t *testing.T) {
	t.Parallel()
	paths := config.PathsIn(t.TempDir())
	write(t, paths.Connections, "[[connection]]\nname = \"pg\"\ndriver = \"postgres\"\nhost = \"${PGHOST}\"\n")
	opts, closeLog, err := Prepare(paths, []string{"-c", "pg"}, noEnv)
	if err != nil {
		t.Fatal(err)
	}
	closeLog()
	if got := opts.Start.Target.Conn.Host; got != "${PGHOST}" || opts.Start.Target.Conn.Temporary {
		t.Fatalf("host %q temporary %v", got, opts.Start.Target.Conn.Temporary)
	}
}

func TestPrepareStoreWarningsJoinTheStartupWarnings(t *testing.T) {
	t.Parallel()
	paths := config.PathsIn(t.TempDir())
	write(t, paths.Connections, "[[connection]]\nname = \"a\"\ndriver = \"sqlite\"\npath = \"a.db\"\nbogus = 1\n")
	opts, closeLog, err := Prepare(paths, nil, noEnv)
	if err != nil {
		t.Fatal(err)
	}
	closeLog()
	if !strings.Contains(strings.Join(opts.Warnings, "|"), `unknown key "bogus"`) {
		t.Fatalf("warnings %q", opts.Warnings)
	}
}

func TestPrepareInvalidConnectionsFile(t *testing.T) {
	t.Parallel()
	paths := config.PathsIn(t.TempDir())
	write(t, paths.Connections, "[[connection\n")
	if _, _, err := Prepare(paths, nil, noEnv); err == nil || !strings.Contains(err.Error(), "connections.toml") {
		t.Fatalf("error %v", err)
	}
}

func TestPrepareNoColorAndLogFromTheEnvironment(t *testing.T) {
	t.Parallel()
	paths := config.PathsIn(t.TempDir())
	opts, closeLog, err := Prepare(paths, nil, envOf(map[string]string{"NO_COLOR": "1", "VANITAS_LOG": "debug"}))
	if err != nil {
		t.Fatal(err)
	}
	closeLog()
	if !opts.NoColor {
		t.Fatal("NO_COLOR ignored")
	}
	if _, err := os.Stat(paths.Log); err != nil {
		t.Fatalf("no log file: %v", err)
	}
}

func TestUnknownCommandErrorHidesAPassword(t *testing.T) {
	t.Parallel()
	err := validateTarget(nil, []string{"app:s3cr3t-Pw@host:5432/app"})
	if err == nil || strings.Contains(err.Error(), "s3cr3t-Pw") || !strings.Contains(err.Error(), "***@host") {
		t.Fatalf("error %v", err)
	}
}

// A failed connection with debug logging writes a log that mentions the attempt and never the
// password of the URL (S-02-02).
func TestDebugLogNeverHoldsTheURLPassword(t *testing.T) {
	paths := config.PathsIn(t.TempDir())
	const secret = "s3cr3t-Pw"
	opts, closeLog, err := Prepare(paths, []string{"postgres://app:" + secret + "@127.0.0.1:1/app"}, envOf(map[string]string{"VANITAS_LOG": "debug"}))
	if err != nil {
		t.Fatal(err)
	}
	screen := connectScreen(t, opts)
	closeLog()
	log, err := os.ReadFile(paths.Log)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(log), "connect") || strings.Contains(string(log), secret) {
		t.Fatalf("log:\n%s", log)
	}
	if strings.Contains(screen, secret) || !strings.Contains(screen, "could not connect to postgres://app:***@127.0.0.1:1/app") {
		t.Fatalf("screen:\n%s", screen)
	}
}

// connectScreen starts the app, finishes its first connection attempt and returns the screen.
func connectScreen(t *testing.T, opts app.Options) string {
	t.Helper()
	m := app.New(opts)
	next, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = next.(app.Model)
	next, _ = m.Update(m.Init()())
	return ansi.Strip(next.(app.Model).View().Content)
}

// drivers.go links the concrete drivers in: a SQLite target fails on its path, not on the driver.
func TestDriversAreRegistered(t *testing.T) {
	t.Parallel()
	paths := config.PathsIn(t.TempDir())
	opts, closeLog, err := Prepare(paths, []string{"./missing-dir/x.db"}, noEnv)
	if err != nil {
		t.Fatal(err)
	}
	closeLog()
	s := connectScreen(t, opts)
	if strings.Contains(s, "unknown driver") || !strings.Contains(s, "could not connect to ./missing-dir/x.db") {
		t.Fatalf("screen:\n%s", s)
	}
}
