package acceptance

import (
	"context"
	"testing"

	"github.com/cucumber/godog"
)

// TestQueryTabServersFeature runs the server scenarios; they are all @integration but the
// read-only SQLite one, so without -tags integration the tag filter leaves that one.
func TestQueryTabServersFeature(t *testing.T) {
	runFeature(t, "query_tab_servers", func(sc *godog.ScenarioContext) {
		w := &tuiWorld{}
		sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
			queryWorld(t, w)
			// these scenarios have no Background: the directory comes first
			return ctx, w.emptyDir()
		})
		sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
			w.end()
			return ctx, nil
		})
		registerTUISteps(sc, w)
		registerQueryRunSteps(sc, w)
	})
}
