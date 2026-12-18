package app

import (
	"bytes"
	"errors"
	"log/slog"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/allanmedeiros71/vanitas/internal/clipboard"
	"github.com/allanmedeiros71/vanitas/internal/ui/grid"
)

type recorder struct {
	text string
	err  error
}

func (r *recorder) WriteAll(text string) error { r.text = text; return r.err }

// collect runs a command and the batch it returns, gathering the messages.
func collect(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}
	switch msg := cmd().(type) {
	case tea.BatchMsg:
		var out []tea.Msg
		for _, c := range msg {
			out = append(out, collect(c)...)
		}
		return out
	default:
		return []tea.Msg{msg}
	}
}

func copyModel(t *testing.T, c clipboard.Copier) Model {
	t.Helper()
	opts := testOptions(t, "vanitas")
	opts.Clipboard = c
	return sized(newTestModel(t, opts), 120, 40)
}

func TestCopyUsesTheSystemClipboard(t *testing.T) {
	t.Parallel()
	rec := &recorder{}
	m := copyModel(t, clipboard.Copier{System: rec})
	next, cmd := m.Update(grid.CopyMsg{Text: "a", What: "cell"})
	msgs := collect(cmd)
	if rec.text != "a" {
		t.Fatalf("clipboard holds %q", rec.text)
	}
	for _, msg := range msgs {
		if _, ok := msg.(tea.RawMsg); ok {
			t.Fatalf("OSC 52 sent although the system clipboard worked: %v", msgs)
		}
	}
	m = next.(Model)
	if m.status != "" {
		t.Fatalf("status %q before the copy finished", m.status)
	}
	m = send(m, msgs...)
	if m.status != "copied cell" || m.statusKind != statusSuccess {
		t.Fatalf("status %q kind %v", m.status, m.statusKind)
	}
}

func TestCopyFallsBackToOSC52(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]clipboard.Copier{
		"zero value":   {},
		"ssh":          {System: &recorder{}, SSH: true},
		"write failed": {System: &recorder{err: errors.New("no display")}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := copyModel(t, c)
			_, cmd := m.Update(grid.CopyMsg{Text: "a", What: "cell"})
			var raw tea.RawMsg
			found := false
			for _, msg := range collect(cmd) {
				if r, ok := msg.(tea.RawMsg); ok {
					raw, found = r, true
				}
			}
			if !found || raw.Msg != ansi.SetSystemClipboard("a") {
				t.Fatalf("raw message %v (found %v)", raw, found)
			}
			m = send(m, collect(cmd)...)
			if m.status != "copied cell" {
				t.Fatalf("status %q", m.status)
			}
		})
	}
}

func TestCopyKeepsNoTextInTheModel(t *testing.T) {
	t.Parallel()
	m := copyModel(t, clipboard.Copier{})
	const secret = "zq-secret-cell"
	next, cmd := m.Update(grid.CopyMsg{Text: secret, What: "cell"})
	m = send(next.(Model), collect(cmd)...)
	if strings.Contains(m.status, secret) || strings.Contains(screen(m), secret) {
		t.Fatal("the copied text is on the screen or in the status")
	}
}

func TestCopyDoesNotLog(t *testing.T) {
	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(old) })
	m := copyModel(t, clipboard.Copier{System: &recorder{err: errors.New("fail")}})
	next, cmd := m.Update(grid.CopyMsg{Text: "zq-secret-cell", What: "cell"})
	send(next.(Model), collect(cmd)...)
	if strings.Contains(buf.String(), "zq-secret-cell") {
		t.Fatalf("the log has the copied text: %s", buf.String())
	}
}
