package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/allanmedeiros71/vanitas/internal/conn"
	"github.com/allanmedeiros71/vanitas/internal/db"
	"github.com/allanmedeiros71/vanitas/internal/db/dialect"
)

// fakeConn is an open connection that only counts Close calls.
type fakeConn struct {
	db.Conn
	info   db.ServerInfo
	closed atomic.Int32
}

func (c *fakeConn) ServerInfo() db.ServerInfo { return c.info }

func (c *fakeConn) Introspector() db.Introspector { return fakeIntro{} }

// fakeIntro serves a server with the database "app", the schema "public" and no objects.
type fakeIntro struct{ db.Introspector }

func (fakeIntro) Databases(context.Context) ([]string, error) { return []string{"app"}, nil }

func (fakeIntro) Schemas(context.Context, string) ([]string, error) {
	return []string{"public"}, nil
}

func (fakeIntro) Objects(context.Context, string, string) ([]db.Object, error) { return nil, nil }

func (fakeIntro) PrimaryKey(context.Context, db.ObjectRef) ([]string, error) { return nil, nil }

func (fakeIntro) EstimatedRowCount(context.Context, db.ObjectRef) (int64, bool, error) {
	return 0, false, nil
}

func (c *fakeConn) Close() error { c.closed.Add(1); return nil }

// fakeDriver opens a fakeConn named after cfg.Name. Host "down" fails, host "auth" wants the
// password "right". Its errors repeat the password, as a careless driver might.
type fakeDriver struct{}

func (fakeDriver) Name() string { return "fake" }

func (fakeDriver) Dialect() dialect.Dialect { return nil }

var (
	fakeMu    sync.Mutex
	fakeConns = map[string]*fakeConn{}
)

func (fakeDriver) Open(_ context.Context, cfg db.Config) (db.Conn, error) {
	switch {
	case cfg.Host == "down":
		return nil, fmt.Errorf("fake: connection refused (password %q)", cfg.Password)
	case cfg.Host == "auth" && cfg.Password != "right":
		return nil, fmt.Errorf("fake: password %q rejected: %w", cfg.Password, db.ErrAuth)
	}
	c := &fakeConn{info: db.ServerInfo{Product: "Fake", Version: "1.0", Database: cfg.Database}}
	fakeMu.Lock()
	fakeConns[cfg.Name] = c
	fakeMu.Unlock()
	return c, nil
}

func init() { db.Register("fake", fakeDriver{}) }

func fakeConnFor(t *testing.T, name string) *fakeConn {
	t.Helper()
	fakeMu.Lock()
	defer fakeMu.Unlock()
	c := fakeConns[name]
	if c == nil {
		t.Fatalf("no fake connection %q was opened", name)
	}
	return c
}

func target(name, host, database string) conn.Target {
	return conn.Target{Conn: conn.Connection{Name: name, Driver: "fake", Host: host, Database: database, Temporary: true}}
}

// started builds a sized model that connects to t at start and has finished doing so.
func started(t *testing.T, tg conn.Target) Model {
	t.Helper()
	opts := testOptions(t, "vanitas")
	opts.Start.Target = &tg
	m := newTestModel(t, opts)
	if got := m.status; got != "Connecting to "+tg.Conn.Name+"…" {
		t.Fatalf("status before connecting %q", got)
	}
	m = sized(m, 120, 40)
	return runCmd(m, m.Init())
}

func title(m Model) string { return strings.Split(screen(m), "\n")[0] }

func TestTitleBar(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		conn  conn.Connection
		title string
	}{
		{"t-saved", conn.Connection{Name: "t-saved", Host: "h", Database: "app"}, "vanitas ─ conn: t-saved ─ db: app"},
		{
			"postgres://app:***@h:5432/app",
			conn.Connection{Name: "postgres://app:***@h:5432/app", Host: "h", Database: "app"},
			"vanitas ─ conn: postgres://app:***@h:5432/app ─ db: app",
		},
		{"t-ro", conn.Connection{Name: "t-ro", Host: "h", Database: "app", ReadOnly: true}, "vanitas ─ conn: t-ro (RO) ─ db: app"},
		{"t-prod", conn.Connection{Name: "t-prod", Host: "h", Database: "app", Production: true}, "vanitas ─ conn: t-prod (PROD) ─ db: app"},
		{
			"t-both",
			conn.Connection{Name: "t-both", Host: "h", Database: "app", ReadOnly: true, Production: true},
			"vanitas ─ conn: t-both (RO, PROD) ─ db: app",
		},
		{"t-nodb", conn.Connection{Name: "t-nodb", Host: "h"}, "vanitas ─ conn: t-nodb"},
		{"t-file", conn.Connection{Name: "t-file", Host: "h", Database: "seed.db"}, "vanitas ─ conn: t-file ─ db: seed.db"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			tc.conn.Driver = "fake"
			m := started(t, conn.Target{Conn: tc.conn})
			got := strings.TrimRight(title(m), " ")
			if got != tc.title {
				t.Fatalf("title %q, want %q", got, tc.title)
			}
			if strings.Contains(got, "s3cr3t") {
				t.Fatalf("title shows the password: %q", got)
			}
		})
	}
}

func TestNoConnectionTitle(t *testing.T) {
	t.Parallel()
	m := sized(newTestModel(t, testOptions(t, "vanitas")), 120, 40)
	if got := strings.TrimRight(title(m), " "); got != "vanitas ─ no connection" {
		t.Fatalf("title %q", got)
	}
	if !strings.Contains(screen(m), "No connection") {
		t.Fatal("explorer lacks the empty text")
	}
}

func TestConnectedStatusAndExplorer(t *testing.T) {
	t.Parallel()
	m := started(t, target("s-ok", "up", "app"))
	if !strings.Contains(screen(m), "connected to s-ok · Fake 1.0") {
		t.Fatalf("status missing:\n%s", screen(m))
	}
	if m.statusKind != statusSuccess {
		t.Fatalf("status kind %v", m.statusKind)
	}
	if s := screen(m); !strings.Contains(s, "▾ app") || !strings.Contains(s, "▸ public") || strings.Contains(s, "│Fake 1.0") {
		t.Fatalf("explorer tree missing:\n%s", s)
	}
}

func TestProductionTitleUsesTheProductionStyle(t *testing.T) {
	t.Parallel()
	tg := target("s-prod", "up", "app")
	tg.Conn.Production = true
	m := started(t, tg)
	if m.session.production != true || !strings.Contains(m.View().Content, "(PROD)") {
		t.Fatal("production flag lost")
	}
	if m.st.TitleProduction.Render("x") == m.st.Title.Render("x") {
		t.Fatal("the production title is styled like a normal title")
	}
}

func TestSwitchClosesTheOldConnectionOnlyAfterTheNewOneWorks(t *testing.T) {
	t.Parallel()
	m := started(t, target("sw-a", "up", "a"))
	a := fakeConnFor(t, "sw-a")

	// B fails: A stays open and the title does not change
	m, cmd := m.startConnect(target("sw-bad", "down", "b"))
	m = runCmd(m, cmd)
	if a.closed.Load() != 0 {
		t.Fatal("A was closed although B failed")
	}
	if got := strings.TrimRight(title(m), " "); got != "vanitas ─ conn: sw-a ─ db: a" {
		t.Fatalf("title changed to %q", got)
	}
	if !strings.Contains(screen(m), "could not connect to sw-bad: fake: connection refused") || m.statusKind != statusError {
		t.Fatalf("no error status:\n%s", screen(m))
	}

	// B works: A is closed, B is the connection
	m, cmd = m.startConnect(target("sw-b", "up", "b"))
	m = runCmd(m, cmd)
	if a.closed.Load() != 1 {
		t.Fatalf("A closed %d times", a.closed.Load())
	}
	if b := fakeConnFor(t, "sw-b"); b.closed.Load() != 0 {
		t.Fatal("B was closed")
	}
	if got := strings.TrimRight(title(m), " "); got != "vanitas ─ conn: sw-b ─ db: b" {
		t.Fatalf("title %q", got)
	}
}

func TestConnectErrorHidesThePassword(t *testing.T) {
	t.Parallel()
	tg := target("redact", "down", "app")
	tg.Password = "s3cr3t-Pw"
	m := started(t, tg)
	s := screen(m)
	if strings.Contains(s, "s3cr3t-Pw") || !strings.Contains(s, "could not connect to redact: fake: connection refused (password \"***\")") {
		t.Fatalf("unexpected screen:\n%s", s)
	}
}

func TestPasswordPromptConnectsAndStoresNothing(t *testing.T) {
	t.Parallel()
	m := started(t, target("pw-ok", "auth", "app"))
	s := screen(m)
	if !strings.Contains(s, "Password for pw-ok") || m.overlay != overlayPrompt {
		t.Fatalf("no prompt:\n%s", s)
	}
	if !strings.Contains(s, "enter connect  esc cancel") {
		t.Fatalf("prompt footer missing:\n%s", s)
	}
	m = presses(m, "r", "i", "g", "h", "t")
	if s := screen(m); strings.Contains(s, "right") || !strings.Contains(s, "•••••") {
		t.Fatalf("typed text visible or not masked:\n%s", s)
	}
	m = presses(m, "enter")
	if m.overlay != overlayNone || m.pending != nil {
		t.Fatalf("prompt still open (%v) or target pending (%v)", m.overlay, m.pending)
	}
	if got := strings.TrimRight(title(m), " "); got != "vanitas ─ conn: pw-ok ─ db: app" {
		t.Fatalf("title %q", got)
	}
}

func TestWrongPasswordIsAnErrorNotAnotherPrompt(t *testing.T) {
	t.Parallel()
	m := started(t, target("pw-bad", "auth", "app"))
	m = presses(m, "b", "a", "d", "p", "w", "enter")
	s := screen(m)
	if m.overlay != overlayNone || strings.Contains(s, "Password for") {
		t.Fatalf("prompt reopened:\n%s", s)
	}
	if !strings.Contains(s, "could not connect to pw-bad: fake: password \"***\" rejected") || strings.Contains(s, "badpw") {
		t.Fatalf("unexpected status:\n%s", s)
	}
}

func TestPasswordPromptCancel(t *testing.T) {
	t.Parallel()
	m := started(t, target("pw-cancel", "auth", "app"))
	m = presses(m, "x", "esc")
	if m.overlay != overlayNone || m.pending != nil || !strings.Contains(screen(m), "connection cancelled") {
		t.Fatalf("not cancelled:\n%s", screen(m))
	}
	if strings.Contains(title(m), "conn:") {
		t.Fatal("a connection is open")
	}
}

func TestDisconnect(t *testing.T) {
	t.Parallel()
	m := started(t, target("dc", "up", "app"))
	c := fakeConnFor(t, "dc")
	m = presses(m, "space", "x")
	if c.closed.Load() != 1 {
		t.Fatalf("closed %d times", c.closed.Load())
	}
	s := screen(m)
	if got := strings.TrimRight(title(m), " "); got != "vanitas ─ no connection" || !strings.Contains(s, "disconnected from dc") {
		t.Fatalf("after disconnect:\n%s", s)
	}
	m = presses(m, "space", "x")
	if !strings.Contains(screen(m), "not connected") {
		t.Fatalf("no 'not connected':\n%s", screen(m))
	}
	if err := m.Close(); err != nil || c.closed.Load() != 1 {
		t.Fatalf("Close after disconnect: %v, closed %d", err, c.closed.Load())
	}
}

func TestCloseReleasesTheConnection(t *testing.T) {
	t.Parallel()
	m := started(t, target("quit", "up", "app"))
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	if got := fakeConnFor(t, "quit").closed.Load(); got != 1 {
		t.Fatalf("closed %d times", got)
	}
	if err := (Model{}).Close(); err != nil {
		t.Fatalf("zero model Close: %v", err)
	}
}

func TestCloseFailureIsShown(t *testing.T) {
	t.Parallel()
	m := started(t, target("closefail", "up", "app"))
	m = send(m, disconnectedMsg{name: "closefail", err: errors.New("boom")})
	if !strings.Contains(screen(m), "could not close closefail: boom") {
		t.Fatalf("no close error:\n%s", screen(m))
	}
}

func TestStartWithWarningsKeepsThem(t *testing.T) {
	t.Parallel()
	opts := testOptions(t, "vanitas")
	opts.Warnings = []string{"a warning"}
	tg := target("warned", "up", "")
	opts.Start.Target = &tg
	if got := newTestModel(t, opts).status; got != "a warning" {
		t.Fatalf("status %q", got)
	}
}
