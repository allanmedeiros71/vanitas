// Package acceptance runs the Gherkin scenarios against the product boundary.
package acceptance

import (
	"context"
	"runtime"
	"strings"
	"testing"

	"github.com/cucumber/godog"
)

// tagFilter returns the godog tag expression: @unix scenarios assume Unix paths or file modes,
// so they are excluded on Windows (D-20); @integration scenarios need Docker and run only
// under -tags integration.
func tagFilter(goos string, integration bool) string {
	var excluded []string
	if goos == "windows" {
		excluded = append(excluded, "~@unix")
	}
	if !integration {
		excluded = append(excluded, "~@integration")
	}
	return strings.Join(excluded, " && ")
}

func TestTagFilter(t *testing.T) {
	for _, tc := range []struct {
		goos        string
		integration bool
		want        string
	}{
		{"windows", false, "~@unix && ~@integration"},
		{"windows", true, "~@unix"},
		{"linux", false, "~@integration"},
		{"linux", true, ""},
		{"darwin", false, "~@integration"},
		{"darwin", true, ""},
	} {
		if got := tagFilter(tc.goos, tc.integration); got != tc.want {
			t.Errorf("tagFilter(%q, %v) = %q, want %q", tc.goos, tc.integration, got, tc.want)
		}
	}
}

// taskTagFilter restricts base to the scenarios tagged with one of tasks. godog tag filters use
// "&&" for AND and "," for OR (lowest precedence, no parentheses), so each task tag is ANDed
// with base and the results are ORed. No tasks means no restriction.
func taskTagFilter(base string, tasks []string) string {
	if len(tasks) == 0 {
		return base
	}
	parts := make([]string, len(tasks))
	for i, task := range tasks {
		parts[i] = task
		if base != "" {
			parts[i] = task + " && " + base
		}
	}
	return strings.Join(parts, ",")
}

func TestTaskTagFilter(t *testing.T) {
	for _, tc := range []struct {
		base  string
		tasks []string
		want  string
	}{
		{"~@integration", []string{"@T-03-03", "@T-03-04"}, "@T-03-03 && ~@integration,@T-03-04 && ~@integration"},
		{"", []string{"@T-03-03", "@T-03-04"}, "@T-03-03,@T-03-04"},
		{"~@integration", nil, "~@integration"},
		{"", nil, ""},
	} {
		if got := taskTagFilter(tc.base, tc.tasks); got != tc.want {
			t.Errorf("taskTagFilter(%q, %v) = %q, want %q", tc.base, tc.tasks, got, tc.want)
		}
	}
}

func TestRunFeatureTasksSelectsByTag(t *testing.T) {
	// No scenario of cli.feature carries this tag, so none may run.
	runFeatureTasks(t, "cli", []string{"@T-00-00"}, func(sc *godog.ScenarioContext) {
		sc.Before(func(ctx context.Context, s *godog.Scenario) (context.Context, error) {
			t.Errorf("scenario %q ran although its tag is not selected", s.Name)
			return ctx, nil
		})
	})
}

// runFeatureTasks is runFeature restricted to the scenarios of tasks, for a feature file that is
// only partly implemented.
func runFeatureTasks(t *testing.T, name string, tasks []string, init func(*godog.ScenarioContext)) {
	t.Helper()
	suite := godog.TestSuite{
		ScenarioInitializer: init,
		Options: &godog.Options{
			Format:   "pretty",
			Paths:    []string{"features/" + name + ".feature"},
			Strict:   true,
			Tags:     taskTagFilter(tagFilter(runtime.GOOS, integrationBuild), tasks),
			TestingT: t,
		},
	}
	if suite.Run() != 0 {
		t.Fatalf("feature %s failed", name)
	}
}

// exceptTagFilter excludes the scenarios tagged with any of tasks from base (godog: "~@tag").
func exceptTagFilter(base string, tasks []string) string {
	terms := make([]string, 0, len(tasks)+1)
	if base != "" {
		terms = append(terms, base)
	}
	for _, task := range tasks {
		terms = append(terms, "~"+task)
	}
	return strings.Join(terms, " && ")
}

func TestExceptTagFilter(t *testing.T) {
	for _, tc := range []struct {
		base  string
		tasks []string
		want  string
	}{
		{"~@integration", []string{"@T-03-04"}, "~@integration && ~@T-03-04"},
		{"", []string{"@T-03-04"}, "~@T-03-04"},
		{"", []string{"@T-03-04", "@T-03-05"}, "~@T-03-04 && ~@T-03-05"},
		{"~@integration", nil, "~@integration"},
		{"", nil, ""},
	} {
		if got := exceptTagFilter(tc.base, tc.tasks); got != tc.want {
			t.Errorf("exceptTagFilter(%q, %v) = %q, want %q", tc.base, tc.tasks, got, tc.want)
		}
	}
}

// runFeatureExcept is runFeature without the scenarios of tasks, which a later task implements.
func runFeatureExcept(t *testing.T, name string, tasks []string, init func(*godog.ScenarioContext)) {
	t.Helper()
	suite := godog.TestSuite{
		ScenarioInitializer: init,
		Options: &godog.Options{
			Format:   "pretty",
			Paths:    []string{"features/" + name + ".feature"},
			Strict:   true,
			Tags:     exceptTagFilter(tagFilter(runtime.GOOS, integrationBuild), tasks),
			TestingT: t,
		},
	}
	if suite.Run() != 0 {
		t.Fatalf("feature %s failed", name)
	}
}

// runFeature runs features/<name>.feature in strict mode.
func runFeature(t *testing.T, name string, init func(*godog.ScenarioContext)) {
	t.Helper()
	suite := godog.TestSuite{
		ScenarioInitializer: init,
		Options: &godog.Options{
			Format:   "pretty",
			Paths:    []string{"features/" + name + ".feature"},
			Strict:   true,
			Tags:     tagFilter(runtime.GOOS, integrationBuild),
			TestingT: t,
		},
	}
	if suite.Run() != 0 {
		t.Fatalf("feature %s failed", name)
	}
}
