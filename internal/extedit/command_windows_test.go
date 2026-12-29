package extedit

import "testing"

func TestCommandLine(t *testing.T) {
	t.Parallel()
	path := `C:\Users\A & B\Temp\vanitas-1\query.sql`
	cmd := Command("code --wait", path)
	want := `cmd /S /C "code --wait "C:\Users\A & B\Temp\vanitas-1\query.sql""`
	if cmd.SysProcAttr == nil || cmd.SysProcAttr.CmdLine != want {
		t.Errorf("SysProcAttr %+v, want CmdLine %q", cmd.SysProcAttr, want)
	}
}
