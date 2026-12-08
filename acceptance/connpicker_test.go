package acceptance

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/cucumber/godog"
	"github.com/zalando/go-keyring"

	"github.com/allanmedeiros71/vanitas/internal/conn"
)

// pickerWorld is the session world plus what the picker scenarios read from the screen.
type pickerWorld struct{ sessionWorld }

// pickerSteps lets the integration build add its steps (the seed servers).
var pickerSteps []func(*godog.ScenarioContext, *pickerWorld)

// pickerRow is one connection row of the picker as drawn: `› ● name  driver  target  tags`.
type pickerRow struct {
	selected bool
	name     string
	line     string
}

var pickerRowRE = regexp.MustCompile(`^│([› ]) [● ] (\S+)`)

// rows reads the connection rows from the screen, in order.
func (w *pickerWorld) rows() []pickerRow {
	var out []pickerRow
	for _, line := range strings.Split(w.screen(), "\n") {
		if m := pickerRowRE.FindStringSubmatch(line); m != nil {
			out = append(out, pickerRow{selected: m[1] == "›", name: m[2], line: line})
		}
	}
	return out
}

func (w *pickerWorld) names() []string {
	var out []string
	for _, r := range w.rows() {
		out = append(out, r.name)
	}
	return out
}

// emptyDir is the shell world's, in a directory whose name does not match the filter "sh".
func (w *pickerWorld) emptyDir() error {
	dir, err := os.MkdirTemp("", "vanitas-pick-")
	if err != nil {
		return err
	}
	w.dir = dir
	w.setEnv("VANITAS_CONFIG_DIR", dir)
	w.setEnv("VANITAS_LOG", "")
	_ = os.Unsetenv("NO_COLOR")
	return nil
}

// press knows the keys the picker uses beyond the shell world's.
func (w *pickerWorld) press(s string) error {
	named := map[string]rune{"up": tea.KeyUp, "down": tea.KeyDown, "backspace": tea.KeyBackspace, "left": tea.KeyLeft, "right": tea.KeyRight}
	code, ok := named[s]
	if !ok {
		return w.sessionWorld.press(s)
	}
	w.keys = append(w.keys, s)
	return w.send(tea.KeyPressMsg{Code: code})
}

var pickerNamesRE = regexp.MustCompile(`"([^"]*)"`)

// lists checks the names of the rows against the quoted names in list, in order.
func (w *pickerWorld) lists(list string) error {
	var want []string
	for _, m := range pickerNamesRE.FindAllStringSubmatch(list, -1) {
		want = append(want, m[1])
	}
	if got := w.names(); !slices.Equal(got, want) {
		return fmt.Errorf("the picker lists %q, want %q:\n%s", got, want, w.screen())
	}
	return nil
}

func (w *pickerWorld) rowShows(name, a, b string) error {
	for _, r := range w.rows() {
		if r.name != name {
			continue
		}
		for _, text := range []string{a, b} {
			if !strings.Contains(r.line, text) {
				return fmt.Errorf("the row %q is %q, it lacks %q", name, r.line, text)
			}
		}
		return nil
	}
	return fmt.Errorf("no row %q:\n%s", name, w.screen())
}

// selectRow moves down until the row of name is the selected one.
func (w *pickerWorld) selectRow(name string) error {
	for range len(w.rows()) {
		for _, r := range w.rows() {
			if r.selected && r.name == name {
				return nil
			}
		}
		if err := w.press("down"); err != nil {
			return err
		}
	}
	return fmt.Errorf("no row %q to select:\n%s", name, w.screen())
}

var targetRE = regexp.MustCompile(`^(?:([^@]+)@)?([^:/]+):(\d+)(?:/(.*))?$`)

// savedConnections writes the connections of the table; a password goes to the keyring.
func (w *pickerWorld) savedConnections(t *godog.Table) error {
	s, _, err := conn.Load(filepath.Join(w.dir, "connections.toml"))
	if err != nil {
		return err
	}
	cols := map[string]int{}
	for i, c := range t.Rows[0].Cells {
		cols[c.Value] = i
	}
	for _, row := range t.Rows[1:] {
		cell := func(name string) string { return row.Cells[cols[name]].Value }
		c := conn.Connection{Name: cell("name"), Driver: cell("driver"), Color: cell("color")}
		flags := cell("flags")
		c.ReadOnly, c.Production = strings.Contains(flags, "RO"), strings.Contains(flags, "PROD")
		if c.Driver == "sqlite" {
			c.Path = filepath.Join(w.dir, cell("target"))
		} else {
			m := targetRE.FindStringSubmatch(cell("target"))
			if m == nil {
				return fmt.Errorf("target %q is not user@host:port/database", cell("target"))
			}
			c.User, c.Host, c.Database = m[1], m[2], m[4]
			c.Port, _ = strconv.Atoi(m[3])
		}
		if err := s.Add(c); err != nil {
			return err
		}
		if pw := cell("password"); pw != "" {
			if err := (conn.Keyring{}).Set(c.Name, pw); err != nil {
				return err
			}
		}
	}
	return s.Save()
}

func (w *pickerWorld) noSavedConnections() error {
	return os.WriteFile(filepath.Join(w.dir, "connections.toml"), nil, 0o600)
}

// finishWhile runs the pending command and checks the status no longer shows progress.
func (w *pickerWorld) finishWhile(progress string) error {
	if err := w.finish(); err != nil {
		return err
	}
	if got := w.row(1); strings.HasPrefix(strings.TrimSpace(got), progress) {
		return fmt.Errorf("still busy: %q", got)
	}
	return nil
}

// maskPath replaces dir by $DIR in s; the separator that follows it becomes "/", so the goldens
// are the same on every OS.
func maskPath(s, dir, sep string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, dir+sep, "$DIR/"), dir, "$DIR")
}

// maskDir turns the scenario directory into $DIR and pads the line back to its width before the
// right border: the random name of the directory would otherwise move the border.
func (w *pickerWorld) maskDir(screen string) string {
	lines := strings.Split(screen, "\n")
	for i, line := range lines {
		if !strings.Contains(line, w.dir) {
			continue
		}
		width := len([]rune(line))
		body := strings.TrimRight(strings.TrimSuffix(maskPath(line, w.dir, string(filepath.Separator)), "│"), " ")
		lines[i] = body + strings.Repeat(" ", max(0, width-1-len([]rune(body)))) + "│"
	}
	return strings.Join(lines, "\n")
}

// golden compares the screen with a golden file, the scenario directory masked.
func (w *pickerWorld) golden(name string) error {
	path := filepath.Join(goldenDir, name+".golden")
	got := w.maskDir(w.screen())
	if f := flag.Lookup("update"); f != nil && f.Value.String() == "true" {
		return os.WriteFile(path, []byte(got), 0o600)
	}
	want, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return err
	}
	if exp := strings.ReplaceAll(string(want), "\r\n", "\n"); exp != got {
		return fmt.Errorf("screen differs from %s:\n%s", path, got)
	}
	return nil
}

func (w *pickerWorld) fileHas(text string) error {
	data, err := os.ReadFile(filepath.Join(w.dir, "connections.toml"))
	if err != nil {
		return err
	}
	if !strings.Contains(string(data), unescape(text)) {
		return fmt.Errorf("the connections file lacks %q:\n%s", unescape(text), data)
	}
	return nil
}

func (w *pickerWorld) keyringHolds(password, name string) error {
	got, err := (conn.Keyring{}).Get(name)
	if err != nil {
		return err
	}
	if got != password {
		return fmt.Errorf("the keyring holds a different password for %q", name)
	}
	return nil
}

func (w *pickerWorld) brokenKeyring() { keyring.MockInitWithError(errors.New("no secret service")) }

func (w *pickerWorld) footerIs(want string) error {
	if got := strings.TrimSpace(w.row(0)); got != want {
		return fmt.Errorf("footer %q, want %q", got, want)
	}
	return nil
}

func (w *pickerWorld) typePath(name string) error { return w.typeText(filepath.Join(w.dir, name)) }

func (w *pickerWorld) savedWithUser(name, user, host, driver string) error {
	s, _, err := conn.Load(filepath.Join(w.dir, "connections.toml"))
	if err != nil {
		return err
	}
	if err := s.Add(conn.Connection{Name: name, Driver: driver, User: user, Host: host}); err != nil {
		return err
	}
	return s.Save()
}

// formRow is one field row of the connection form as drawn: `│ › label  value │`.
type formRow struct {
	focused bool
	label   string
	value   string
}

var formRowRE = regexp.MustCompile(`│ ([› ]) +(\S.*?) {2,}(.*?)\s*│\s*$`)

// formRows reads the field rows from the screen, in order.
func (w *pickerWorld) formRows() []formRow {
	var out []formRow
	for _, line := range strings.Split(w.screen(), "\n") {
		if m := formRowRE.FindStringSubmatch(line); m != nil {
			out = append(out, formRow{focused: m[1] == "›", label: m[2], value: m[3]})
		}
	}
	return out
}

// formIndex returns the position of the row called label and of the focused row.
func (w *pickerWorld) formIndex(label string) (target, current, n int, err error) {
	rows := w.formRows()
	target, current = -1, -1
	for i, r := range rows {
		if r.label == label {
			target = i
		}
		if r.focused {
			current = i
		}
	}
	if target < 0 || current < 0 {
		return 0, 0, 0, fmt.Errorf("no form field %q:\n%s", label, w.screen())
	}
	return target, current, len(rows), nil
}

func (w *pickerWorld) formFieldIs(label, want string) error {
	target, _, _, err := w.formIndex(label)
	if err != nil {
		return err
	}
	if got := w.formRows()[target].value; got != want {
		return fmt.Errorf("the form field %q is %q, want %q", label, got, want)
	}
	return nil
}

// fillForm goes to each named field with tab or shift+tab, clears it and types the value.
func (w *pickerWorld) fillForm(t *godog.Table) error {
	for _, row := range t.Rows[1:] {
		label, value := row.Cells[0].Value, row.Cells[1].Value
		target, current, n, err := w.formIndex(label)
		if err != nil {
			return err
		}
		forward := (target - current + n) % n
		key, steps := "tab", forward
		if forward > n-forward {
			key, steps = "shift+tab", n-forward
		}
		for range steps {
			if err := w.press(key); err != nil {
				return err
			}
		}
		for _, k := range []string{"ctrl+u", "ctrl+k"} {
			if err := w.press(k); err != nil {
				return err
			}
		}
		if err := w.typeText(value); err != nil {
			return err
		}
	}
	return nil
}

func (w *pickerWorld) fileLacks(text string) error {
	data, err := os.ReadFile(filepath.Join(w.dir, "connections.toml"))
	if err != nil {
		return err
	}
	if strings.Contains(string(data), unescape(text)) {
		return fmt.Errorf("the connections file contains %q:\n%s", unescape(text), data)
	}
	return nil
}

// pickerTagFilter selects the scenarios of the picker feature that run on this platform.
func pickerTagFilter(goos string, integration bool) string {
	return tagFilter(goos, integration)
}

func TestConnpickerFeature(t *testing.T) {
	suite := godog.TestSuite{
		ScenarioInitializer: func(sc *godog.ScenarioContext) { initPickerSteps(t, sc) },
		Options: &godog.Options{
			Format:   "pretty",
			Paths:    []string{"features/connpicker.feature"},
			Strict:   true,
			Tags:     pickerTagFilter(runtime.GOOS, integrationBuild),
			TestingT: t,
		},
	}
	if suite.Run() != 0 {
		t.Fatal("feature connpicker failed")
	}
}

func initPickerSteps(t *testing.T, sc *godog.ScenarioContext) {
	w := &pickerWorld{}
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		*w = pickerWorld{sessionWorld{shellWorld: shellWorld{t: t}, env: map[string]string{}, keepPicker: true}}
		return ctx, nil
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		w.end()
		keyring.MockInit() // the next scenario starts with an empty keyring
		return ctx, nil
	})
	text := `"((?:[^"\\]|\\.)*)"`
	sc.Step(`^an empty configuration directory$`, w.emptyDir)
	sc.Step(`^a working keyring$`, w.workingKeyring)
	sc.Step(`^a copy of the SQLite seed database named "([^"]*)"$`, w.seedCopy)
	sc.Step(`^a terminal of (\d+)x(\d+)$`, w.terminal)
	sc.Step(`^the saved connections:$`, w.savedConnections)
	sc.Step(`^no saved connections$`, w.noSavedConnections)
	sc.Step(`^I start vanitas without arguments$`, w.startPlain)
	sc.Step(`^I start vanitas with "([^"]*)"$`, w.startWith)
	sc.Step(`^I press `+text+`$`, w.press)
	sc.Step(`^I type `+text+`$`, w.typeText)
	sc.Step(`^I select "([^"]*)"$`, w.selectRow)
	sc.Step(`^the connection finishes$`, w.finish)
	sc.Step(`^the test finishes$`, func() error { return w.finishWhile("Testing") })
	sc.Step(`^the save finishes$`, w.finish)
	// the validation messages hold bare quotes, so this one runs to the last quote of the line
	sc.Step(`^the screen shows "(.*)"$`, w.showsText)
	sc.Step(`^the screen does not show `+text+`$`, w.notShows)
	sc.Step(`^the screen does not contain `+text+`$`, w.notShows)
	sc.Step(`^the status bar contains `+text+`$`, w.statusShows)
	sc.Step(`^the footer contains `+text+`$`, w.footerContains)
	sc.Step(`^the popup lists "([^"]*)" with "([^"]*)"$`, w.popupLists)
	sc.Step(`^the picker lists (.+?)(?: in this order)?$`, w.lists)
	sc.Step(`^the row "([^"]*)" shows "([^"]*)" and "([^"]*)"$`, w.rowShows)
	sc.Step(`^the connections file does not contain `+text+`$`, w.fileLacks)
	sc.Step(`^the keyring holds nothing for "([^"]*)"$`, w.keyringEmpty)
	sc.Step(`^the keyring holds "([^"]*)" for "([^"]*)"$`, w.keyringHolds)
	sc.Step(`^the keyring is unavailable$`, w.brokenKeyring)
	sc.Step(`^the connections file contains `+text+`$`, w.fileHas)
	sc.Step(`^the footer is "([^"]*)"$`, w.footerIs)
	sc.Step(`^the screen matches the golden file `+text+`$`, w.golden)
	sc.Step(`^I fill the form with:$`, w.fillForm)
	sc.Step(`^the form field "([^"]*)" is "([^"]*)"$`, w.formFieldIs)
	sc.Step(`^I type the path of the SQLite file "([^"]*)"$`, w.typePath)
	sc.Step(`^the saved connection "([^"]*)" with user "([^"]*)" and host "([^"]*)" for driver "([^"]*)"$`, w.savedWithUser)
	for _, add := range pickerSteps {
		add(sc, w)
	}
}
