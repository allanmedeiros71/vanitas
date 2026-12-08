package conn

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

const maxPasswordOutput = 64 << 10

// runPasswordCommand runs the user's password_command and returns what it prints. Its output
// and stderr never appear in an error (S-02-05).
func runPasswordCommand(ctx context.Context, name, command string, timeout time.Duration) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.CommandContext(ctx, "cmd", "/C", command) // #nosec G204 -- user-configured command from connections.toml (D-23)
	} else {
		cmd = exec.CommandContext(ctx, "sh", "-c", command) // #nosec G204 -- user-configured command from connections.toml (D-23)
	}
	killTreeOnCancel(cmd)
	cmd.WaitDelay = time.Second
	cmd.Stdin = nil
	cmd.Stderr = nil
	// Stdout is a plain writer, so WaitDelay closes the pipe even when a grandchild keeps it open.
	out := &cappedBuffer{}
	cmd.Stdout = out
	err := cmd.Run()
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return "", fmt.Errorf("connection %q: password_command timed out after %s", name, timeout)
	}
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return "", fmt.Errorf("connection %q: password_command failed: exit status %d", name, ee.ExitCode())
		}
		return "", fmt.Errorf("connection %q: password_command failed", name)
	}
	pw := strings.TrimSuffix(out.String(), "\n")
	if strings.HasSuffix(out.String(), "\r\n") {
		pw = strings.TrimSuffix(out.String(), "\r\n")
	}
	if pw == "" {
		return "", fmt.Errorf("connection %q: password_command printed an empty password", name)
	}
	return pw, nil
}

// cappedBuffer keeps the first maxPasswordOutput bytes and drops the rest without failing,
// so the command never blocks on a full pipe.
// It does not embed bytes.Buffer: its promoted ReadFrom would bypass the cap.
type cappedBuffer struct{ buf bytes.Buffer }

func (b *cappedBuffer) Write(p []byte) (int, error) {
	if room := maxPasswordOutput - b.buf.Len(); room > 0 {
		b.buf.Write(p[:min(room, len(p))])
	}
	return len(p), nil
}

func (b *cappedBuffer) String() string { return b.buf.String() }
