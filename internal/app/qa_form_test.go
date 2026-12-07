package app

import (
	"strings"
	"testing"
)

// The form's test uses the stored password when the field is left empty (S-06, Test). After a
// rename the password is still stored under the old name until the form is saved, so the test
// must find it by the connection's original name.
func TestFormTestAfterRenameUsesTheStoredPassword(t *testing.T) {
	t.Parallel()
	m, sec, _ := pickerModel(t, savedConn("qa-rn-old", "auth"))
	sec.m["qa-rn-old"] = "right"
	m = presses(m, "e")
	m = presses(m, "ctrl+u", "ctrl+k")
	m = typeIn(m, "qa-rn-new")
	m = presses(m, "ctrl+t")
	status, _ := lastLines(m)
	if !m.formOpen || status != "connection ok: Fake 1.0" {
		t.Fatalf("form open %v, status %q\n%s", m.formOpen, status, screen(m))
	}
	if strings.Contains(screen(m), "right") {
		t.Fatalf("password on screen:\n%s", screen(m))
	}
}
