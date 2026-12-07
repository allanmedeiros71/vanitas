//go:build unix

package conn

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A timed-out password_command must not leave its children running (S-02-05 / T-02-07 Context:
// kill the process tree). The background subtree writes a marker one second later.
func TestRunPasswordCommandTimeoutKillsChildren(t *testing.T) {
	t.Parallel()
	marker := filepath.Join(t.TempDir(), "marker")
	cmd := "(sleep 1; echo leaked > " + marker + ") & sleep 5"
	_, err := runPasswordCommand(context.Background(), "c", cmd, 200*time.Millisecond)
	if err == nil {
		t.Fatal("no error")
	}
	time.Sleep(2 * time.Second)
	if _, statErr := os.Stat(marker); statErr == nil {
		t.Errorf("a child of the timed-out password_command kept running and wrote %s", marker)
	}
}
