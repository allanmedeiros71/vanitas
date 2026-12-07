//go:build unix

package conn

import (
	"os/exec"
	"syscall"
)

// killTreeOnCancel starts the shell in its own process group and kills the whole group when
// the context ends, so a timed-out password_command leaves no child running (S-02-05).
func killTreeOnCancel(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
}
