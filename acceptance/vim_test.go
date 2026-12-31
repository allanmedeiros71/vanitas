package acceptance

import (
	"context"
	"testing"

	"github.com/cucumber/godog"
)

func TestVimFeature(t *testing.T) {
	runFeature(t, "vim", func(sc *godog.ScenarioContext) {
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
		registerCompletionSteps(sc, w)
		sc.Step(`^the popup lists "([^"]*)" with "([^"]*)"$`, w.popupLists)
	})
}
