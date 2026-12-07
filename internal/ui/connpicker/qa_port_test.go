package connpicker

import "testing"

// QA: the spec says an empty Port saves as 0 (the default), not as a validation error.
func TestQAEmptyPortSavesZeroNotAnError(t *testing.T) {
	t.Parallel()
	f := typed(newForm(t, nil, false), "team")
	f.inputs[fPort].SetValue("")
	f2, msg := send(f, "ctrl+s")
	save, ok := msg.(SaveMsg)
	if !ok {
		t.Fatalf("got %T, want SaveMsg (error: %q)", msg, f2.err)
	}
	if save.Conn.Port != 0 {
		t.Errorf("port %d, want 0", save.Conn.Port)
	}
}
