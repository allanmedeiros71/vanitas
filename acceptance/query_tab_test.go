package acceptance

import (
	"context"
	"testing"
	"time"

	"github.com/cucumber/godog"

	"github.com/allanmedeiros71/vanitas/internal/ui/querytab"
)

// queryWorld resets the world for a query tab scenario: commands slower than 50 ms run in
// background, so a long query never blocks a key press.
func queryWorld(t *testing.T, w *tuiWorld) {
	*w = tuiWorld{
		sessionWorld: sessionWorld{shellWorld: shellWorld{t: t, asyncAfter: 50 * time.Millisecond}, env: map[string]string{}},
		baseSessions: querytab.OpenSessions(),
	}
}

func TestQueryTabFeature(t *testing.T) {
	runFeatureTasks(t, "query_tab", []string{"@T-04-02", "@T-04-05", "@T-04-06"}, func(sc *godog.ScenarioContext) {
		w := &tuiWorld{}
		sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
			queryWorld(t, w)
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
