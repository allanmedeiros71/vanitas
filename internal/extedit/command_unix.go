//go:build unix

package extedit

import "os/exec"

// Command runs the configured editor command on path. Only command is shell text: path is an
// argument of the shell (S-05-01).
func Command(command, path string) *exec.Cmd {
	return exec.Command("sh", "-c", command+` "$1"`, "sh", path) // #nosec G204 -- user-configured editor command (D-68)
}
