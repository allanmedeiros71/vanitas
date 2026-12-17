package acceptance

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/cucumber/godog"
)

// The steps of the query tab features share the TUI world, so they join its steps here.
func init() { tuiSteps = append(tuiSteps, registerQuerySteps) }

func registerQuerySteps(sc *godog.ScenarioContext, w *tuiWorld) {
	text := `"((?:[^"\\]|\\.)*)"`
	sc.Step(`^I type in the editor:$`, func(doc *godog.DocString) error { return w.pasteInEditor(doc.Content) })
	sc.Step(`^I move the editor cursor to line (\d+), column (\d+)$`, w.moveEditorCursor)
	sc.Step(`^the editor shows `+text+`$`, w.editorShows)
	sc.Step(`^the editor does not show `+text+`$`, w.editorLacks)
	sc.Step(`^the results show `+text+`$`, w.resultsShow)
	sc.Step(`^the focused panel is `+text+`$`, w.focused)
	sc.Step(`^the footer contains `+text+`$`, w.footerContains)
	sc.Step(`^the editor holds a generated buffer of (\d+) lines$`, w.generatedBuffer)
}

// pasteInEditor pastes doc into the focused editor.
func (w *tuiWorld) pasteInEditor(doc string) error {
	if w.model.Focused() != "Editor" {
		return fmt.Errorf("the editor is not focused (%s is)", w.model.Focused())
	}
	return w.send(tea.PasteMsg{Content: doc})
}

// editorHas reports whether t is in the editor: in its text, or on the screen when the buffer is
// empty (the placeholder).
func (w *tuiWorld) editorHas(t string) (bool, error) {
	got, ok := w.model.EditorText()
	if !ok {
		return false, fmt.Errorf("no query tab is active:\n%s", w.screen())
	}
	t = unescape(t)
	if strings.Contains(got, t) {
		return true, nil
	}
	return got == "" && strings.Contains(w.screen(), t), nil
}

func (w *tuiWorld) editorShows(t string) error {
	if ok, err := w.editorHas(t); err != nil || !ok {
		if err == nil {
			err = fmt.Errorf("the editor does not show %q:\n%s", unescape(t), w.screen())
		}
		return err
	}
	return nil
}

func (w *tuiWorld) editorLacks(t string) error {
	ok, err := w.editorHas(t)
	if err != nil {
		return err
	}
	if ok {
		return fmt.Errorf("the editor shows %q:\n%s", unescape(t), w.screen())
	}
	return nil
}

// resultsShow looks at the Results panel: from its top border to the status bar, right of the
// explorer.
func (w *tuiWorld) resultsShow(t string) error {
	lines := strings.Split(w.screen(), "\n")
	start := -1
	for i := 0; i < len(lines)-2; i++ {
		if r := []rune(lines[i]); len(r) > explorerW && strings.Contains(string(r[explorerW:]), "Results") {
			start = i
			break
		}
	}
	if start < 0 {
		return fmt.Errorf("no Results panel on the screen:\n%s", w.screen())
	}
	for _, line := range lines[start : len(lines)-2] {
		if r := []rune(line); len(r) > explorerW && strings.Contains(string(r[explorerW:]), unescape(t)) {
			return nil
		}
	}
	return fmt.Errorf("the results do not show %q:\n%s", unescape(t), w.screen())
}

// pressKey sends a key that parseKey does not know.
func (w *tuiWorld) pressKey(code rune) error { return w.send(tea.KeyPressMsg{Code: code}) }

// moveEditorCursor reaches line, column with key presses only.
func (w *tuiWorld) moveEditorCursor(line, col int) error {
	cursor := func() (int, error) {
		l, _, ok := w.model.EditorCursor()
		if !ok {
			return 0, fmt.Errorf("no query tab is active")
		}
		return l, nil
	}
	_ = w.screen() // the editor learns its page size when it is drawn
	cur, err := cursor()
	if err != nil {
		return err
	}
	for cur > 1 {
		if err := w.pressKey(tea.KeyPgUp); err != nil {
			return err
		}
		next, _ := cursor()
		if next >= cur {
			break
		}
		cur = next
	}
	if err := w.pressKey(tea.KeyHome); err != nil {
		return err
	}
	if err := w.pageTo(line); err != nil {
		return err
	}
	if err := w.pressKey(tea.KeyHome); err != nil {
		return err
	}
	for range col - 1 {
		if err := w.pressKey(tea.KeyRight); err != nil {
			return err
		}
	}
	return nil
}

// pageTo moves down to line with page downs while a whole page still fits, then line downs.
func (w *tuiWorld) pageTo(line int) error {
	cur, _ := w.editorLine()
	// a page is never taller than the terminal, so a page down cannot pass the line
	for line-cur >= w.height {
		if err := w.pressKey(tea.KeyPgDown); err != nil {
			return err
		}
		next, _ := w.editorLine()
		if next == cur {
			break
		}
		cur = next
	}
	for cur < line {
		if err := w.pressKey(tea.KeyDown); err != nil {
			return err
		}
		next, _ := w.editorLine()
		if next == cur {
			return fmt.Errorf("the editor cursor stays on line %d, want %d", cur, line)
		}
		cur = next
	}
	return nil
}

func (w *tuiWorld) editorLine() (int, bool) {
	l, _, ok := w.model.EditorCursor()
	return l, ok
}

// generatedBuffer pastes n numbered statements.
func (w *tuiWorld) generatedBuffer(n int) error {
	var b strings.Builder
	for i := 1; i <= n; i++ {
		if i > 1 {
			b.WriteByte('\n')
		}
		fmt.Fprintf(&b, "SELECT %d, 'text %d' FROM t WHERE id = %d;", i, i, i)
	}
	return w.pasteInEditor(b.String())
}
