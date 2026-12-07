//go:build windows

package conn

import (
	"os/exec"
	"strconv"
)

// killTreeOnCancel kills the process tree of a timed-out password_command, best effort: taskkill
// /T, then the direct child alone if taskkill fails (S-02-05).
func killTreeOnCancel(cmd *exec.Cmd) {
	cmd.Cancel = func() error {
		pid := strconv.Itoa(cmd.Process.Pid)
		if err := exec.Command("taskkill", "/T", "/F", "/PID", pid).Run(); err != nil {
			return cmd.Process.Kill()
		}
		return nil
	}
}
