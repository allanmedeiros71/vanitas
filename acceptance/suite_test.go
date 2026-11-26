// Package acceptance runs the Gherkin scenarios against the product boundary.
package acceptance

import (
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
