package acceptance

import (
	"context"
	"testing"

	"github.com/cucumber/godog"
)

func TestQueryTabFeature(t *testing.T) {
	runFeatureTasks(t, "query_tab", []string{"@T-04-02", "@T-04-05"}, func(sc *godog.ScenarioContext) {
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
		sc.Step(`^the popup lists "([^"]*)" with "([^"]*)"$`, w.popupLists)
	})
}
