package acceptance

import (
	"context"
	"testing"

	"github.com/cucumber/godog"
)

// TestVimFeature runs the scenarios of the vim mode that exist so far.
func TestVimFeature(t *testing.T) {
	runFeatureTasks(t, "vim", []string{"@T-05-03"}, func(sc *godog.ScenarioContext) {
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
		sc.Step(`^the popup lists "([^"]*)" with "([^"]*)"$`, w.popupLists)
	})
}
