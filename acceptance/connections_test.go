package acceptance

import (
	"testing"

	"github.com/cucumber/godog"
)

func TestConnectionsFeature(t *testing.T) {
	runFeature(t, "connections", func(sc *godog.ScenarioContext) {
		w := &connWorld{}
		registerConnSteps(sc, w)
		sc.Step(`^the connections are loaded$`, w.load)
		sc.Step(`^there are (\d+) connections$`, w.count)
		sc.Step(`^connection "([^"]*)" has driver "([^"]*)" and target "([^"]*)"$`, w.hasDriverAndTarget)
		sc.Step(`^connection "([^"]*)" is read-only$`, w.isReadOnly)
		sc.Step(`^I parse the target "([^"]*)"$`, w.parse)
		sc.Step(`^the target has driver "([^"]*)" and target "([^"]*)"$`, w.targetIs)
		sc.Step(`^the target is named "([^"]*)"$`, w.targetNamed)
		sc.Step(`^the connections are saved again$`, w.saveAgain)
		sc.Step(`^a connection error "`+`((?:[^"\\]|\\.)*)"$`, w.connectionError)
		sc.Step(`^the error is redacted for the password "([^"]*)"$`, w.redact)
		sc.Step(`^the redacted error is "([^"]*)"$`, w.redactedIs)
	})
}
