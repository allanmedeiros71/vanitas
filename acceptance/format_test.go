package acceptance

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/cucumber/godog"

	"github.com/allanmedeiros71/vanitas/internal/sqlfmt"
)

type formatWorld struct {
	tuiWorld
	sqlparseWorld
	formatted string
}

func TestFormatFeature(t *testing.T) {
	runFeature(t, "format", func(sc *godog.ScenarioContext) {
		w := &formatWorld{}
		sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
			queryWorld(t, &w.tuiWorld)
			w.sqlparseWorld, w.formatted = sqlparseWorld{}, ""
			return ctx, nil
		})
		sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
			w.end()
			return ctx, nil
		})
		registerTUISteps(sc, &w.tuiWorld)
		registerQueryRunSteps(sc, &w.tuiWorld)
		sc.Step(`^the SQL dialect "([^"]*)"$`, w.setDialect)
		sc.Step(`(?s)^I format the SQL "(.*)"$`, w.format)
		sc.Step(`(?s)^the formatted SQL is "(.*)"$`, w.formattedIs)
		sc.Step(`^formatting it again changes nothing$`, w.formatAgain)
	})
}

func (w *formatWorld) format(sql string) error {
	out, err := sqlfmt.Format(strings.ReplaceAll(sql, `\n`, "\n"), w.dialect)
	w.formatted = out
	return err
}

func (w *formatWorld) formattedIs(want string) error {
	if want = strings.ReplaceAll(want, `\n`, "\n"); w.formatted != want {
		return fmt.Errorf("the formatted SQL is %q, want %q", w.formatted, want)
	}
	return nil
}

func (w *formatWorld) formatAgain() error {
	again, err := sqlfmt.Format(w.formatted, w.dialect)
	if err != nil || again != w.formatted {
		return fmt.Errorf("formatting again gives %q (%w), want %q", again, err, w.formatted)
	}
	return nil
}
