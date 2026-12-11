package acceptance

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cucumber/godog"

	"github.com/allanmedeiros71/vanitas/internal/db"
)

// structureWorld adds the DDL of the last introspector call to the session world.
type structureWorld struct {
	sessionWorld
	ddl string
}

// askDDL opens conn-less: it takes the DDL of ref from the open connection and keeps it.
func (w *structureWorld) askDDL(ctx context.Context, c db.Conn, ref db.ObjectRef) error {
	defer func() { _ = c.Close() }()
	ddl, err := c.Introspector().DDL(ctx, ref)
	if err != nil {
		return err
	}
	w.ddl = ddl
	return nil
}

func (w *structureWorld) sqliteDDL(file, qualified string) error {
	schema, name, ok := strings.Cut(qualified, ".")
	if !ok {
		return fmt.Errorf("%q is not schema.name", qualified)
	}
	ctx := context.Background()
	c, err := db.Open(ctx, db.Config{Driver: "sqlite", Path: filepath.Join(w.dir, file)})
	if err != nil {
		return err
	}
	return w.askDDL(ctx, c, db.ObjectRef{Database: schema, Schema: schema, Name: name})
}

func (w *structureWorld) ddlContains(text string) error {
	if want := unescape(text); !strings.Contains(w.ddl, want) {
		return fmt.Errorf("the DDL does not contain %q:\n%s", want, w.ddl)
	}
	return nil
}

// structureSteps lets the integration build add its steps (the seed servers).
var structureSteps []func(*godog.ScenarioContext, *structureWorld)

func TestStructureFeature(t *testing.T) {
	runFeatureTasks(t, "structure", []string{"@T-03-02"}, func(sc *godog.ScenarioContext) {
		w := &structureWorld{}
		sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
			*w = structureWorld{sessionWorld: sessionWorld{shellWorld: shellWorld{t: t}, env: map[string]string{}}}
			return ctx, nil
		})
		sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
			w.end()
			return ctx, nil
		})
		text := `"((?:[^"\\]|\\.)*)"`
		sc.Step(`^an empty configuration directory$`, w.emptyDir)
		// The clipboard fake arrives with T-03-09; T-03-10 makes this step real.
		sc.Step(`^a working clipboard$`, func() {})
		sc.Step(`^a copy of the SQLite seed database named "([^"]*)"$`, w.seedCopy)
		sc.Step(`^a terminal of (\d+)x(\d+)$`, w.terminal)
		sc.Step(`^I ask the SQLite introspector of "([^"]*)" for the DDL of "([^"]*)"$`, w.sqliteDDL)
		sc.Step(`^the DDL contains `+text+`$`, w.ddlContains)
		for _, add := range structureSteps {
			add(sc, w)
		}
	})
}
