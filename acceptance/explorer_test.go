package acceptance

import (
	"context"
	"testing"

	"github.com/cucumber/godog"
)

func TestExplorerFeature(t *testing.T) {
	runFeatureTasks(t, "explorer", []string{"@T-03-04", "@T-03-05"}, func(sc *godog.ScenarioContext) {
		w := &tuiWorld{}
		sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
			*w = tuiWorld{sessionWorld: sessionWorld{shellWorld: shellWorld{t: t}, env: map[string]string{}}}
			return ctx, nil
		})
		sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
			w.end()
			return ctx, nil
		})
		registerTUISteps(sc, w)
	})
}
