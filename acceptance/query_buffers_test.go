package acceptance

import (
	"context"
	"testing"
	"time"

	"github.com/cucumber/godog"
)

// asyncAfter is how long a command may take inside a key press before it runs in background: the
// debounce of the saves (1 s) must not block the scenario.
const asyncAfter = 50 * time.Millisecond

// processSteps registers the steps of the separate-process scenarios; only Unix builds set it.
var processSteps func(*godog.ScenarioContext, *tuiWorld)

func TestQueryBuffersFeature(t *testing.T) {
	runFeature(t, "query_buffers", func(sc *godog.ScenarioContext) {
		w := &tuiWorld{}
		sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
			queryWorld(t, w)
			w.asyncAfter = asyncAfter
			return ctx, nil
		})
		sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
			w.end()
			return ctx, nil
		})
		registerTUISteps(sc, w)
		registerQueryRunSteps(sc, w)
		sc.Step(`^a new saved connection "([^"]*)" for the SQLite file "([^"]*)"$`, w.newSavedSQLite)
		if processSteps != nil {
			processSteps(sc, w)
		}
	})
}
