// Package clipboard copies text to the system clipboard and tells the caller when it must fall
// back to the OSC 52 terminal sequence (over SSH, or when the system clipboard fails).
package clipboard

import (
	atotto "github.com/atotto/clipboard"
)

// Writer puts text on a clipboard.
type Writer interface{ WriteAll(text string) error }

// System writes to the operating system clipboard.
type System struct{}

// WriteAll implements Writer through the system clipboard.
func (System) WriteAll(text string) error { return atotto.WriteAll(text) }

// Copier copies text, preferring the system clipboard.
type Copier struct {
	System Writer
	// SSH is set in an SSH session, where the system clipboard is the remote machine's.
	SSH bool
}

// FromEnv builds a Copier for the environment: the system clipboard, OSC 52 only over SSH.
func FromEnv(getenv func(string) string) Copier {
	return Copier{System: System{}, SSH: getenv("SSH_TTY") != ""}
}

// Copy writes text to the system clipboard unless SSH is set or System is nil. It reports whether
// the caller must send OSC 52 instead (SSH set, no System, or WriteAll failed). Neither the text
// nor the system error is returned or logged: the text is row data.
func (c Copier) Copy(text string) (osc52 bool) {
	if c.SSH || c.System == nil {
		return true
	}
	return c.System.WriteAll(text) != nil
}
