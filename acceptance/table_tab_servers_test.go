package acceptance

import (
	"context"
	"testing"

	"github.com/cucumber/godog"
)

// TestTableTabServersFeature runs the server scenarios; they are all @integration, so without
// -tags integration the tag filter leaves none to run.
func TestTableTabServersFeature(t *testing.T) {
	runFeature(t, "table_tab_servers", func(sc *godog.ScenarioContext) {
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
