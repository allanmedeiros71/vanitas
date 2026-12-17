package acceptance

import (
	"context"
	"testing"

	"github.com/cucumber/godog"
)

// startRecordingError starts the app like "I start vanitas with"; a startup error is recorded
// as the exit code 1 and the error output, like the command line reports it.
func (w *tuiWorld) startRecordingError(line string) error {
	if err := w.startWith(line); err != nil {
		w.cli.code = 1
		w.cli.stderr.WriteString(err.Error())
	}
	return nil
}

func TestHistoryFeature(t *testing.T) {
	runFeatureTasks(t, "history", []string{"@T-04-02"}, func(sc *godog.ScenarioContext) {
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
		sc.Step(`^a new saved connection "([^"]*)" for the SQLite file "([^"]*)"$`, w.newSavedSQLite)
		sc.Step(`^I start vanitas with "([^"]*)"$`, w.startRecordingError)
		sc.Step(`^the exit code is (\d+)$`, func(want int) error { return w.cli.exitCode(want) })
		sc.Step(`^the error output contains "((?:[^"\\]|\\.)*)"$`, func(s string) error {
			return w.cli.errorContains(unescape(s))
		})
	})
}
