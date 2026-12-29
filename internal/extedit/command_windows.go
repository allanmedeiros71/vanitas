package extedit

import (
	"os/exec"
	"syscall"
)

// Command runs the configured editor command on path through cmd, quoting path; a Windows path
// cannot hold a quote (S-05-01).
func Command(command, path string) *exec.Cmd {
	cmd := exec.Command("cmd") // #nosec G204 -- user-configured editor command (D-68)
	// cmd does not parse its line the way Go quotes arguments: /S strips only the outer quotes
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `cmd /S /C "` + command + ` "` + path + `""`}
	return cmd
}
