package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/allanmedeiros71/vanitas/internal/config"
	"github.com/allanmedeiros71/vanitas/internal/conn"
	"github.com/allanmedeiros71/vanitas/internal/state"
)

// loadStore opens the connections file; its warnings go to stderr.
func loadStore(cmd *cobra.Command) (*conn.Store, error) {
	paths, err := config.ResolvePaths()
	if err != nil {
		return nil, err
	}
	s, warnings, err := conn.Load(paths.Connections)
	if err != nil {
		return nil, err
	}
	for _, w := range warnings {
		_, _ = fmt.Fprintln(cmd.ErrOrStderr(), "warning:", w)
	}
	return s, nil
}

func newConnectionsCommand() *cobra.Command {
	c := &cobra.Command{Use: "connections", Short: "Manage saved connections"}
	c.AddCommand(newConnListCommand(), newConnAddCommand(), newConnRemoveCommand())
	return c
}

func newConnListCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List saved connections",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			s, err := loadStore(cmd)
			if err != nil {
				return err
			}
			list := s.List()
			out := cmd.OutOrStdout()
			if len(list) == 0 {
				_, err := fmt.Fprintln(out, "No saved connections. Add one with: vanitas connections add <name> <url>")
				return err
			}
			tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
			_, _ = fmt.Fprintln(tw, "NAME\tDRIVER\tTARGET\tFLAGS")
			for _, c := range list {
				_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", c.Name, c.Driver, c.Target(), c.Flags())
			}
			return tw.Flush()
		},
	}
}

func newConnAddCommand() *cobra.Command {
	var readOnly, production bool
	var passwordCommand string
	cmd := &cobra.Command{
		Use:   "add <name> <url|file>",
		Short: "Save a connection from a URL or a SQLite file",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			t, err := conn.ParseTarget(args[1])
			if err != nil {
				return err
			}
			c := t.Conn
			c.Name, c.Temporary = args[0], false
			c.ReadOnly, c.Production, c.PasswordCommand = readOnly, production, passwordCommand
			s, err := loadStore(cmd)
			if err != nil {
				return err
			}
			warning, err := conn.SaveConnection(s, conn.Keyring{}, "", c, t.Password)
			if err != nil {
				return err
			}
			if warning != "" {
				_, _ = fmt.Fprintln(cmd.ErrOrStderr(), warning)
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), "saved", c.Name)
			return err
		},
	}
	cmd.Flags().BoolVar(&readOnly, "read-only", false, "open the connection read-only")
	cmd.Flags().BoolVar(&production, "production", false, "mark the connection as production")
	cmd.Flags().StringVar(&passwordCommand, "password-command", "", "command that prints the password")
	return cmd
}

func newConnRemoveCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "remove <name>",
		Short: "Remove a saved connection and its password",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := loadStore(cmd)
			if err != nil {
				return err
			}
			warning, err := conn.DeleteConnection(s, conn.Keyring{}, args[0])
			if err != nil {
				if errors.Is(err, conn.ErrUnknownConnection) {
					return fmt.Errorf("unknown connection %q", args[0])
				}
				return err
			}
			if warning != "" {
				_, _ = fmt.Fprintln(cmd.ErrOrStderr(), warning)
			}
			forgetState(cmd, args[0])
			_, err = fmt.Fprintln(cmd.OutOrStdout(), "removed", args[0])
			return err
		},
	}
}

// forgetState deletes the buffers and the history of a removed connection (D-52). It never
// creates state.db, and a failure is only reported: the connection is already gone.
func forgetState(cmd *cobra.Command, name string) {
	paths, err := config.ResolvePaths()
	if err == nil {
		if _, err = os.Stat(paths.State); errors.Is(err, os.ErrNotExist) {
			return
		}
	}
	if err == nil {
		err = forgetIn(cmd.Context(), paths.State, name)
	}
	if err != nil {
		_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "could not delete the history of %s: %v\n", name, err)
	}
}

func forgetIn(ctx context.Context, path, name string) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	s, err := state.Open(ctx, path)
	if err != nil {
		return err
	}
	err = s.ForgetConnection(ctx, name)
	if cerr := s.Close(); err == nil {
		err = cerr
	}
	return err
}
