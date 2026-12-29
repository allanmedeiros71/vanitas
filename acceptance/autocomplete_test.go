package acceptance

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/cucumber/godog"

	"github.com/allanmedeiros71/vanitas/internal/sqlcomplete"
)

func TestAutocompleteFeature(t *testing.T) { runCompletionFeature(t, "autocomplete") }

// TestAutocompleteServersFeature runs the server scenarios; they are all @integration, so without
// -tags integration the tag filter leaves none to run.
func TestAutocompleteServersFeature(t *testing.T) { runCompletionFeature(t, "autocomplete_servers") }

func runCompletionFeature(t *testing.T, name string) {
	runFeature(t, name, func(sc *godog.ScenarioContext) {
		w := &tuiWorld{}
		sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
			queryWorld(t, w)
			w.asyncAfter = asyncAfter
			w.scenarioEnded = make(chan struct{})
			// the server scenarios have no Background: the directory comes first
			if name == "autocomplete_servers" {
				return ctx, w.emptyDir()
			}
			return ctx, nil
		})
		sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
			close(w.scenarioEnded)
			w.end()
			return ctx, nil
		})
		registerTUISteps(sc, w)
		registerQueryRunSteps(sc, w)
		registerCompletionSteps(sc, w)
	})
}

// registerCompletionSteps adds the steps about the completion popup.
func registerCompletionSteps(sc *godog.ScenarioContext, w *tuiWorld) {
	text := `"((?:[^"\\]|\\.)*)"`
	sc.Step(`^the completion finishes loading$`, w.completionFinishes)
	sc.Step(`^the completion lists `+text+` as `+text+`$`, w.completionLists)
	sc.Step(`^the completion does not list `+text+`$`, w.completionLacks)
	sc.Step(`^the selected completion is `+text+`$`, w.completionSelected)
	sc.Step(`^the completion is closed$`, w.completionClosed)
	sc.Step(`^the metadata of "users" takes 5 seconds to load$`, func() { w.loadDelay = 5 * time.Second })
}

func (w *tuiWorld) completionFinishes() error {
	return w.drain(func() bool { return !w.model.CompletionLoading() }, 10*time.Second)
}

func (w *tuiWorld) completionItems() ([]sqlcomplete.Item, int, error) {
	items, selected, ok := w.model.Completion()
	if !ok {
		return nil, 0, fmt.Errorf("no completion popup is shown:\n%s", w.screen())
	}
	return items, selected, nil
}

func (w *tuiWorld) completionLists(name, kind string) error {
	items, _, err := w.completionItems()
	if err != nil {
		return err
	}
	for _, it := range items {
		if it.Name == unescape(name) && it.Kind == kind {
			return nil
		}
	}
	return fmt.Errorf("the completion lists %v, not %q as %q:\n%s", items, name, kind, w.screen())
}

func (w *tuiWorld) completionLacks(name string) error {
	items, _, err := w.completionItems()
	if err != nil {
		return err
	}
	for _, it := range items {
		if strings.EqualFold(it.Name, unescape(name)) {
			return fmt.Errorf("the completion lists %q as %q", it.Name, it.Kind)
		}
	}
	return nil
}

func (w *tuiWorld) completionSelected(name string) error {
	items, selected, err := w.completionItems()
	if err != nil {
		return err
	}
	if got := items[selected].Name; got != unescape(name) {
		return fmt.Errorf("the selected completion is %q, want %q", got, unescape(name))
	}
	return nil
}

func (w *tuiWorld) completionClosed() error {
	if items, _, ok := w.model.Completion(); ok {
		return fmt.Errorf("the completion is open with %v:\n%s", items, w.screen())
	}
	return nil
}
