// Package cli wires the vanitas command line.
package cli

import (
	"io"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	tea "charm.land/bubbletea/v2"
	"github.com/spf13/cobra"

	"github.com/allanmedeiros71/vanitas/internal/app"
)

// Build information, set by ldflags (-X) at release time.
var (
	version = "dev"
	commit  = "none"
	date    = "unknown"
)

// BuildInfo describes the running binary.
type BuildInfo struct {
	Version string
	Commit  string
	Date    string
}

// NewRootCommand builds the vanitas root command.
func NewRootCommand(info BuildInfo) *cobra.Command {
	var sa startArgs
	root := &cobra.Command{
		Use:          "vanitas [url|file]",
		Short:        "A terminal database client",
		Args:         validateTarget,
		SilenceUsage: true,
		RunE: func(_ *cobra.Command, args []string) error {
			if len(args) == 1 {
				sa.target = args[0]
			}
			return runTUI(sa)
		},
	}
	addStartFlags(root, &sa.connection)
	root.AddCommand(newVersionCommand(info), newConnectionsCommand())
	return root
}

// Execute runs the CLI with the process arguments and returns the exit code.
func Execute() int {
	return execute(BuildInfo{Version: version, Commit: commit, Date: date}, os.Args[1:], os.Stdout, os.Stderr)
}

// execute is Execute with injectable arguments and streams.
func execute(info BuildInfo, args []string, stdout, stderr io.Writer) int {
	root := NewRootCommand(info)
	root.SetOut(stdout)
	root.SetErr(stderr)
	root.SetArgs(args)
	if err := root.Execute(); err != nil {
		return 1
	}
	return 0
}

// quitter is what quitOnHangup stops: the running program.
type quitter interface{ Quit() }

// quitOnHangup quits p when the terminal closes (SIGHUP), the way ctrl+q does, so Close flushes
// the query buffers. The returned function stops watching.
func quitOnHangup(p quitter) (stop func()) {
	hup := make(chan os.Signal, 1)
	done := make(chan struct{})
	signal.Notify(hup, syscall.SIGHUP)
	go func() {
		select {
		case <-hup:
			p.Quit()
		case <-done:
		}
	}()
	return func() {
		signal.Stop(hup)
		close(done)
	}
}

// runTUI loads the startup state and runs the app until it quits.
func runTUI(sa startArgs) error {
	opts, closeLog, err := startup(sa)
	if err != nil {
		return err
	}
	defer closeLog()
	p := tea.NewProgram(app.New(opts))
	stop := quitOnHangup(p)
	final, err := p.Run()
	stop()
	if m, ok := final.(app.Model); ok {
		if cerr := m.Close(); cerr != nil {
			slog.Debug("close connection", "err", cerr)
		}
	}
	return err
}
