package acceptance

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/cucumber/godog"

	"github.com/allanmedeiros71/vanitas/internal/conn"
)

// connWorld is the state shared by the steps of the features that use saved connections.
type connWorld struct {
	dir      string
	env      map[string]string
	store    *conn.Store
	target   conn.Target
	resolved conn.Resolved
	err      error
	redacted string
	rawErr   string
	cleanup  []func()
	timeout  time.Duration
	// mockKeyring is set by the steps that install keyring.MockInit*.
	mockKeyring bool
}

func (w *connWorld) reset() {
	for _, f := range w.cleanup {
		f()
	}
	*w = connWorld{env: map[string]string{}}
}

func (w *connWorld) file() string { return filepath.Join(w.dir, "connections.toml") }

func (w *connWorld) emptyDir() error {
	d, err := os.MkdirTemp("", "vanitas-conn-")
	if err != nil {
		return err
	}
	w.cleanup = append(w.cleanup, func() { _ = os.RemoveAll(d) })
	w.dir = d
	return nil
}

func (w *connWorld) connectionsFile(doc *godog.DocString) error {
	return os.WriteFile(w.file(), []byte(doc.Content+"\n"), 0o600)
}

func (w *connWorld) setEnv(name, value string) { w.env[name] = value }

func (w *connWorld) unsetEnv(name string) { delete(w.env, name) }

func (w *connWorld) load() {
	w.store, _, w.err = conn.Load(w.file())
}

func (w *connWorld) loadedStore() error {
	if w.store != nil {
		return nil
	}
	var err error
	w.store, _, err = conn.Load(w.file())
	return err
}

func (w *connWorld) count(n int) error {
	if w.err != nil {
		return w.err
	}
	if got := len(w.store.List()); got != n {
		return fmt.Errorf("%d connections, want %d", got, n)
	}
	return nil
}

func (w *connWorld) get(name string) (conn.Connection, error) {
	if w.err != nil {
		return conn.Connection{}, w.err
	}
	return w.store.Lookup(name)
}

func (w *connWorld) hasDriverAndTarget(name, driver, target string) error {
	c, err := w.get(name)
	if err != nil {
		return err
	}
	if c.Driver != driver || c.Target() != target {
		return fmt.Errorf("connection %q has driver %q and target %q", name, c.Driver, c.Target())
	}
	return nil
}

func (w *connWorld) isReadOnly(name string) error {
	c, err := w.get(name)
	if err != nil {
		return err
	}
	if !c.ReadOnly {
		return fmt.Errorf("connection %q is not read-only", name)
	}
	return nil
}

func (w *connWorld) parse(s string) { w.target, w.err = conn.ParseTarget(s) }

func (w *connWorld) targetIs(driver, shown string) error {
	if w.err != nil {
		return w.err
	}
	if w.target.Conn.Driver != driver || w.target.Conn.Target() != shown {
		return fmt.Errorf("target has driver %q and target %q", w.target.Conn.Driver, w.target.Conn.Target())
	}
	return nil
}

func (w *connWorld) targetNamed(name string) error {
	if w.err != nil {
		return w.err
	}
	return eq("name", w.target.Conn.Name, name)
}

func (w *connWorld) errorIs(want string) error {
	if w.err == nil {
		return fmt.Errorf("no error, want %q", unescape(want))
	}
	if w.err.Error() != unescape(want) {
		return fmt.Errorf("error %q, want %q", w.err.Error(), unescape(want))
	}
	return nil
}

func (w *connWorld) errorStarts(want string) error {
	if w.err == nil {
		return fmt.Errorf("no error, want one starting with %q", want)
	}
	if !strings.HasPrefix(w.err.Error(), want) {
		return fmt.Errorf("error %q does not start with %q", w.err.Error(), want)
	}
	return nil
}

func (w *connWorld) resolve(name string) error {
	if err := w.loadedStore(); err != nil {
		return err
	}
	c, err := w.store.Lookup(name)
	if err != nil {
		return err
	}
	r := conn.Resolver{
		LookupEnv:      func(k string) (string, bool) { v, ok := w.env[k]; return v, ok },
		CommandTimeout: w.timeout,
	}
	if w.mockKeyring { // never the real OS keyring in tests
		r.Secrets = conn.Keyring{}
	}
	w.resolved, w.err = r.Resolve(context.Background(), c)
	return nil
}

func (w *connWorld) resolvedIs(what, want string) error {
	if w.err != nil {
		return w.err
	}
	c := w.resolved.Config
	var got string
	switch what {
	case "host":
		got = c.Host
	case "user":
		got = c.User
	case "port":
		got = fmt.Sprint(c.Port)
	default:
		return fmt.Errorf("unknown resolved field %q", what)
	}
	return eq("resolved "+what, got, want)
}

func (w *connWorld) saveAgain() error {
	if err := w.loadedStore(); err != nil {
		return err
	}
	return w.store.Save()
}

func (w *connWorld) newSaved(name, target string) error {
	return w.newSavedWith(name, target, "")
}

// newSavedWith saves through SaveConnection, so a URL password lands in the keyring only.
func (w *connWorld) newSavedWith(name, target, command string) error {
	t, err := conn.ParseTarget(target)
	if err != nil {
		return err
	}
	t.Conn.Name = name
	t.Conn.Temporary = false
	t.Conn.PasswordCommand = command
	s, _, err := conn.Load(w.file())
	if err != nil {
		return err
	}
	if _, err := conn.SaveConnection(s, conn.Keyring{}, "", t.Conn, t.Password); err != nil {
		return err
	}
	w.store = s
	return nil
}

func (w *connWorld) timeoutOf(n int) { w.timeout = time.Duration(n) * time.Second }

func (w *connWorld) resolvedPassword(want string) error {
	if w.err != nil {
		return w.err
	}
	return eq("resolved password", w.resolved.Config.Password, want)
}

func (w *connWorld) resolvedTextLacks(secret string) error {
	if w.err != nil {
		return w.err
	}
	for _, text := range []string{w.resolved.Config.String(), fmt.Sprintf("%v %+v %#v", w.resolved.Config, w.resolved.Config, w.resolved.Config)} {
		if strings.Contains(text, secret) {
			return fmt.Errorf("printed configuration contains the password: %s", text)
		}
	}
	return nil
}

func (w *connWorld) fileContains(want string) error {
	data, err := os.ReadFile(w.file())
	if err != nil {
		return err
	}
	if !strings.Contains(string(data), unescape(want)) {
		return fmt.Errorf("connections file does not contain %q:\n%s", unescape(want), data)
	}
	return nil
}

func (w *connWorld) fileLacks(want string) error {
	data, err := os.ReadFile(w.file())
	if err != nil {
		return err
	}
	if strings.Contains(string(data), unescape(want)) {
		return fmt.Errorf("connections file contains %q", unescape(want))
	}
	return nil
}

func (w *connWorld) fileMode(name, want string) error {
	fi, err := os.Stat(filepath.Join(w.dir, name))
	if err != nil {
		return err
	}
	if got := fmt.Sprintf("%04o", fi.Mode().Perm()); got != want {
		return fmt.Errorf("mode %s, want %s", got, want)
	}
	return nil
}

func (w *connWorld) connectionError(text string) { w.rawErr = unescape(text) }

func (w *connWorld) redact(secret string) {
	w.redacted = conn.RedactError(errors.New(w.rawErr), secret).Error()
}

func (w *connWorld) redactedIs(want string) error { return eq("redacted error", w.redacted, want) }

// registerConnSteps wires the connection steps; later features reuse them.
func registerConnSteps(sc *godog.ScenarioContext, w *connWorld) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		w.reset()
		return ctx, nil
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		w.reset()
		return ctx, nil
	})
	const quoted = `((?:[^"\\]|\\.)*)`
	sc.Step(`^an empty configuration directory$`, w.emptyDir)
	sc.Step(`^the connections file:$`, w.connectionsFile)
	sc.Step(`^a new saved connection "([^"]*)" for "([^"]*)"$`, w.newSaved)
	sc.Step(`^the connections file contains "`+quoted+`"$`, w.fileContains)
	sc.Step(`^the connections file does not contain "`+quoted+`"$`, w.fileLacks)
	sc.Step(`^the environment variable "([^"]*)" is "([^"]*)"$`, w.setEnv)
	sc.Step(`^the environment variable "([^"]*)" is not set$`, w.unsetEnv)
	sc.Step(`^connection "([^"]*)" is resolved$`, w.resolve)
	sc.Step(`^the resolved (host|user|port) is "?([^"]*)"?$`, w.resolvedIs)
	sc.Step(`^the file "([^"]*)" has mode "([^"]*)"$`, w.fileMode)
	// outline examples hold bare quotes, so this one runs to the last quote of the line
	sc.Step(`^the error is "(.*)"$`, w.errorIs)
	sc.Step(`^the error starts with "([^"]*)"$`, w.errorStarts)
}
