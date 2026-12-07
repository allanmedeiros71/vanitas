package acceptance

import (
	"context"
	"errors"
	"fmt"
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/cucumber/godog"
	"github.com/zalando/go-keyring"

	"github.com/allanmedeiros71/vanitas/internal/conn"
)

var gapRE = regexp.MustCompile(` {2,}`)

// secretsWorld adds the CLI and the keyring to the connection world.
type secretsWorld struct {
	conn *connWorld
	cli  *cliWorld
	ran  bool // the keyring steps set up before "I run" and check after it
}

func (s *secretsWorld) workingKeyring() {
	keyring.MockInit()
	s.conn.mockKeyring = true
}

func (s *secretsWorld) brokenKeyring() {
	keyring.MockInitWithError(errors.New("no secret service"))
	s.conn.mockKeyring = true
}

func (s *secretsWorld) run(line string) error {
	t := os.Getenv("VANITAS_CONFIG_DIR")
	if err := os.Setenv("VANITAS_CONFIG_DIR", s.conn.dir); err != nil {
		return err
	}
	defer func() { _ = os.Setenv("VANITAS_CONFIG_DIR", t) }()
	s.ran = true
	s.cli.run(line)
	return nil
}

func (s *secretsWorld) keyringHolds(password, name string) error {
	if !s.ran {
		return conn.Keyring{}.Set(name, password)
	}
	got, err := conn.Keyring{}.Get(name)
	if err != nil {
		return err
	}
	return eq("keyring password", got, password)
}

func (s *secretsWorld) keyringEmpty(name string) error {
	if _, err := (conn.Keyring{}).Get(name); !errors.Is(err, conn.ErrSecretNotFound) {
		return fmt.Errorf("keyring lookup gave %w, want not found", err)
	}
	return nil
}

func (s *secretsWorld) listed(table *godog.Table) error {
	var want [][]string
	for _, row := range table.Rows {
		var cells []string
		for _, c := range row.Cells {
			cells = append(cells, c.Value)
		}
		for len(cells) > 0 && cells[len(cells)-1] == "" {
			cells = cells[:len(cells)-1]
		}
		want = append(want, cells)
	}
	var got [][]string
	for _, line := range strings.Split(strings.TrimSpace(s.cli.stdout.String()), "\n") {
		got = append(got, gapRE.Split(strings.TrimRight(line, " "), -1))
	}
	if !reflect.DeepEqual(got, want) {
		return fmt.Errorf("listed %q, want %q", got, want)
	}
	return nil
}

func TestSecretsFeature(t *testing.T) {
	runFeature(t, "secrets", func(sc *godog.ScenarioContext) {
		cw := &connWorld{}
		cl := &cliWorld{}
		s := &secretsWorld{conn: cw, cli: cl}
		registerConnSteps(sc, cw)
		sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
			*cl = cliWorld{}
			cl.noBuildInfo()
			s.ran = false
			return ctx, nil
		})
		sc.Step(`^a working keyring$`, s.workingKeyring)
		sc.Step(`^the keyring is unavailable$`, s.brokenKeyring)
		sc.Step(`^I run "([^"]*)"$`, s.run)
		sc.Step(`^the exit code is (\d+)$`, cl.exitCode)
		sc.Step(`^the output is "([^"]*)"$`, cl.output)
		sc.Step(`^the error output contains "((?:[^"\\]|\\.)*)"$`, func(m string) error {
			return cl.errorContains(strings.ReplaceAll(m, `\"`, `"`))
		})
		sc.Step(`^the listed connections are:$`, s.listed)
		sc.Step(`^the keyring holds "([^"]*)" for "([^"]*)"$`, s.keyringHolds)
		sc.Step(`^the keyring holds nothing for "([^"]*)"$`, s.keyringEmpty)
		sc.Step(`^a new saved connection "([^"]*)" for "([^"]*)" with password command "([^"]*)"$`, cw.newSavedWith)
		sc.Step(`^a password_command timeout of (\d+) seconds?$`, cw.timeoutOf)
		sc.Step(`^the resolved password is "([^"]*)"$`, cw.resolvedPassword)
		sc.Step(`^the resolved configuration printed as text does not contain "([^"]*)"$`, cw.resolvedTextLacks)
	})
}
