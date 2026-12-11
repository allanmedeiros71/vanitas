// Package safe makes untrusted text (database values, catalog names) safe to print: control
// characters, which a terminal would interpret as escape sequences, are shown as visible
// escapes instead (threat S-03-03).
package safe

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// Text returns s on one line: tab is 4 spaces, newline is "↵", carriage return, the other C0
// controls and DEL are `\xNN`, C1 controls are `\u00NN` and invalid UTF-8 bytes are `\xNN`.
func Text(s string) string { return sanitize(s, false) }

// Multiline is Text but keeps newlines and turns "\r\n" into "\n" (for the cell view).
func Multiline(s string) string { return sanitize(s, true) }

func needsChange(s string, keepNewline bool) bool {
	for i := 0; i < len(s); i++ {
		b := s[i]
		if b < 0x20 || b == 0x7f || b >= 0x80 {
			if b < 0x80 {
				if b == '\n' && keepNewline {
					continue
				}
				return true
			}
			r, size := utf8.DecodeRuneInString(s[i:])
			if r == utf8.RuneError && size <= 1 || (r >= 0x80 && r <= 0x9f) {
				return true
			}
			i += size - 1
		}
	}
	return false
}

func sanitize(s string, keepNewline bool) string {
	if !needsChange(s, keepNewline) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s) + 8)
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		switch {
		case r == utf8.RuneError && size <= 1:
			fmt.Fprintf(&b, `\x%02x`, s[i])
		case r == '\t':
			b.WriteString("    ")
		case r == '\n':
			if keepNewline {
				b.WriteByte('\n')
			} else {
				b.WriteString("↵")
			}
		case r == '\r' && keepNewline && strings.HasPrefix(s[i:], "\r\n"):
			// The newline that follows is written on the next turn.
		case r < 0x20 || r == 0x7f:
			fmt.Fprintf(&b, `\x%02x`, r)
		case r >= 0x80 && r <= 0x9f:
			fmt.Fprintf(&b, `\u%04x`, r)
		default:
			b.WriteString(s[i : i+size])
		}
		i += size
	}
	return b.String()
}
