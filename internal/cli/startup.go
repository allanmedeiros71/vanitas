package cli

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/spf13/cobra"

	"github.com/allanmedeiros71/vanitas/internal/app"
	"github.com/allanmedeiros71/vanitas/internal/clipboard"
	"github.com/allanmedeiros71/vanitas/internal/config"
	"github.com/allanmedeiros71/vanitas/internal/conn"
	"github.com/allanmedeiros71/vanitas/internal/extedit"
	"github.com/allanmedeiros71/vanitas/internal/keymap"
	"github.com/allanmedeiros71/vanitas/internal/ui/theme"
)

const defaultTheme = "vanitas"

// startArgs is what the command line asks the app to open: a saved connection or a target.
type startArgs struct {
	connection string
	target     string
}

// addStartFlags declares the flags shared by the root command and Prepare.
func addStartFlags(cmd *cobra.Command, connection *string) {
	cmd.Flags().StringVarP(connection, "connection", "c", "", "open the saved connection `name`")
}

// validateTarget accepts at most one argument. A word that is neither a URL nor a SQLite file is
// reported as an unknown command, the usual cause of such an argument. The text is masked like
// ParseTarget's: a mistyped URL may carry a password before its last "@".
func validateTarget(_ *cobra.Command, args []string) error {
	if err := cobra.MaximumNArgs(1)(nil, args); err != nil {
		return err
	}
	if len(args) == 0 {
		return nil
	}
	if _, err := conn.ParseTarget(args[0]); err == nil || strings.Contains(args[0], "://") {
		return nil
	}
	shown := args[0]
	if i := strings.LastIndex(shown, "@"); i >= 0 {
		shown = "***" + shown[i:]
	}
	return fmt.Errorf("unknown command %q for \"vanitas\" (it is not a URL or a SQLite file either)", shown)
}

// parseStartArgs reads the arguments of the root command: [-c name] [url|file].
func parseStartArgs(args []string) (startArgs, error) {
	var sa startArgs
	cmd := &cobra.Command{Use: "vanitas", Args: validateTarget}
	addStartFlags(cmd, &sa.connection)
	if err := cmd.ParseFlags(args); err != nil {
		return startArgs{}, err
	}
	rest := cmd.Flags().Args()
	if err := cmd.ValidateArgs(rest); err != nil {
		return startArgs{}, err
	}
	if len(rest) == 1 {
		sa.target = rest[0]
	}
	return sa, nil
}

// Startup loads everything with no arguments and the real environment and opens the plain
// shell, not the connection picker.
func Startup() (app.Options, func(), error) {
	paths, err := config.ResolvePaths()
	if err != nil {
		return app.Options{}, nil, err
	}
	return prepare(paths, startArgs{}, os.Getenv)
}

func startup(sa startArgs) (app.Options, func(), error) {
	paths, err := config.ResolvePaths()
	if err != nil {
		return app.Options{}, nil, err
	}
	opts, closeLog, err := prepare(paths, sa, os.Getenv)
	if err == nil {
		openPickerIfBare(&opts, sa)
	}
	return opts, closeLog, err
}

// openPickerIfBare opens the connection picker at start when nothing was asked to connect to.
func openPickerIfBare(opts *app.Options, sa startArgs) {
	opts.Start.Picker = sa.connection == "" && sa.target == ""
}

// Prepare sets up logging, loads settings, keymap, theme and the saved connections, and works
// out what the command-line arguments (`[-c name] [url|file]`) ask to open. The returned function
// releases the log file. Nothing is written to the configuration directory, and no TTY is needed.
func Prepare(paths config.Paths, args []string, getenv func(string) string) (app.Options, func(), error) {
	sa, err := parseStartArgs(args)
	if err != nil {
		return app.Options{}, nil, err
	}
	opts, closeLog, err := prepare(paths, sa, getenv)
	if err == nil {
		openPickerIfBare(&opts, sa)
	}
	return opts, closeLog, err
}

func prepare(paths config.Paths, sa startArgs, getenv func(string) string) (app.Options, func(), error) {
	if sa.connection != "" && sa.target != "" {
		return app.Options{}, nil, errors.New("use either a target or -c, not both")
	}
	opts, closeLog, err := startupIn(paths, getenv("VANITAS_LOG"), getenv("NO_COLOR") != "")
	if err != nil {
		return app.Options{}, nil, err
	}
	opts.Clipboard = clipboard.FromEnv(getenv)
	opts.ExternalEditor = extedit.Resolve(getenv, opts.Settings.ExternalEditor, runtime.GOOS)
	if err := attachConnections(&opts, paths, sa); err != nil {
		closeLog()
		return app.Options{}, nil, err
	}
	return opts, closeLog, nil
}

// attachConnections loads the store and sets the target to connect to at start.
func attachConnections(opts *app.Options, paths config.Paths, sa startArgs) error {
	store, warnings, err := conn.Load(paths.Connections)
	if err != nil {
		return err
	}
	for _, w := range warnings {
		slog.Warn("startup warning", "warning", w)
	}
	opts.Warnings = append(opts.Warnings, warnings...)
	opts.Store = store
	opts.Resolver = conn.Resolver{Secrets: conn.Keyring{}}
	switch {
	case sa.connection != "":
		c, err := store.Lookup(sa.connection)
		if err != nil {
			return err
		}
		opts.Start.Target = &conn.Target{Conn: c}
	case sa.target != "":
		t, err := conn.ParseTarget(sa.target)
		if err != nil {
			return err
		}
		opts.Start.Target = &t
	}
	return nil
}

func startupIn(paths config.Paths, logLevel string, noColor bool) (app.Options, func(), error) {
	closeLog, err := setupLogging(paths, logLevel)
	if err != nil {
		return app.Options{}, nil, err
	}
	opts, err := loadOptions(paths, noColor)
	if err != nil {
		closeLog()
		return app.Options{}, nil, err
	}
	for _, w := range opts.Warnings {
		slog.Warn("startup warning", "warning", w)
	}
	return opts, closeLog, nil
}

func loadOptions(paths config.Paths, noColor bool) (app.Options, error) {
	settings, warnings, err := config.LoadSettings(paths.Settings)
	if err != nil {
		return app.Options{}, err
	}
	overrides, kw, err := keymap.LoadOverrides(paths.Keymap)
	if err != nil {
		return app.Options{}, err
	}
	reg := keymap.Defaults()
	warnings = append(warnings, kw...)
	warnings = append(warnings, reg.Apply(overrides)...)

	th, tw, err := theme.Load(settings.Theme, settings.ThemeOverrides)
	if err != nil {
		warnings = append(warnings, fmt.Sprintf("unknown theme %q, using %q", settings.Theme, defaultTheme))
		if th, tw, err = theme.Load(defaultTheme, settings.ThemeOverrides); err != nil {
			return app.Options{}, err
		}
	}
	warnings = append(warnings, tw...)
	return app.Options{
		Paths: paths, Settings: settings, Registry: reg, Theme: th, Warnings: warnings, NoColor: noColor,
	}, nil
}

// setupLogging appends debug logs to the log file when level is "debug"; otherwise logging is
// discarded and no file is created.
func setupLogging(paths config.Paths, level string) (func(), error) {
	if level != "debug" {
		slog.SetDefault(slog.New(slog.DiscardHandler))
		return func() {}, nil
	}
	if err := os.MkdirAll(paths.Dir, 0o700); err != nil {
		return nil, fmt.Errorf("create log directory: %w", err)
	}
	f, err := os.OpenFile(filepath.Clean(paths.Log), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open log file: %w", err)
	}
	slog.SetDefault(slog.New(slog.NewTextHandler(f, &slog.HandlerOptions{Level: slog.LevelDebug})))
	return func() { closeQuietly(f) }, nil
}

func closeQuietly(c io.Closer) { _ = c.Close() }
