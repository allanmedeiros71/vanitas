package app

import (
	"bytes"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/allanmedeiros71/vanitas/internal/clipboard"
	"github.com/allanmedeiros71/vanitas/internal/ui/grid"
)

// A copy must not log the text nor the What value (S-03-04), on both the system clipboard path
// and the OSC 52 fallback path.
func TestCopyDoesNotLogWhatOrText(t *testing.T) {
	for name, c := range map[string]clipboard.Copier{
		"system clipboard": {System: &recorder{}},
		"osc52 fallback":   {System: &recorder{err: errors.New("fail")}},
	} {
		t.Run(name, func(t *testing.T) {
			var buf bytes.Buffer
			old := slog.Default()
			slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
			t.Cleanup(func() { slog.SetDefault(old) })
			m := copyModel(t, c)
			next, cmd := m.Update(grid.CopyMsg{Text: "zq-text-marker", What: "zq-what-marker"})
			send(next.(Model), collect(cmd)...)
			for _, marker := range []string{"zq-text-marker", "zq-what-marker"} {
				if strings.Contains(buf.String(), marker) {
					t.Fatalf("the log has %q: %s", marker, buf.String())
				}
			}
		})
	}
}
