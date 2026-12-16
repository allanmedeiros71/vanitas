package acceptance

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/cucumber/godog"

	"github.com/allanmedeiros71/vanitas/internal/db"
	"github.com/allanmedeiros71/vanitas/internal/ui/grid"
)

// structureWorld adds the DDL of the last introspector call to the session world.
type structureWorld struct {
	tuiWorld
	ddl string
}

// structureGrid is the grid of the table tab's active sub-tab.
func (w *structureWorld) structureGrid() (grid.Snapshot, error) {
	snap, ok := w.model.GridSnapshot()
	if !ok {
		return snap, fmt.Errorf("no table tab is open:\n%s", w.screen())
	}
	return snap, nil
}

func (w *structureWorld) gridHasColumns(list string) error {
	snap, err := w.structureGrid()
	if err != nil {
		return err
	}
	if want := strings.Split(unescape(list), ", "); !slices.Equal(snap.Columns, want) {
		return fmt.Errorf("the structure grid has the columns %q, want %q:\n%s", snap.Columns, want, w.screen())
	}
	return nil
}

// gridHasRowWith wants one row in which each text is a substring of some cell.
func (w *structureWorld) gridHasRowWith(texts ...string) error {
	snap, err := w.structureGrid()
	if err != nil {
		return err
	}
	for _, row := range snap.Rows {
		all := true
		for _, t := range texts {
			want := unescape(t)
			all = all && slices.ContainsFunc(row, func(c grid.Cell) bool { return strings.Contains(c.Full, want) })
		}
		if all {
			return nil
		}
	}
	return fmt.Errorf("no structure row has %q:\n%s", texts, w.screen())
}

// gridHasRow wants a row whose cells equal the "|"-separated, trimmed parts.
func (w *structureWorld) gridHasRow(spec string) error {
	snap, err := w.structureGrid()
	if err != nil {
		return err
	}
	parts := strings.Split(unescape(spec), "|")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	for _, row := range snap.Rows {
		full := make([]string, len(row))
		for i, c := range row {
			full[i] = c.Full
		}
		if slices.Equal(full, parts) {
			return nil
		}
	}
	return fmt.Errorf("no structure row is %q:\n%s", parts, w.screen())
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
	runFeature(t, "structure", func(sc *godog.ScenarioContext) {
		w := &structureWorld{}
		sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
			*w = structureWorld{tuiWorld: tuiWorld{sessionWorld: sessionWorld{shellWorld: shellWorld{t: t}, env: map[string]string{}}}}
			return ctx, nil
		})
		sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
			w.end()
			return ctx, nil
		})
		text := `"((?:[^"\\]|\\.)*)"`
		registerTUISteps(sc, &w.tuiWorld)
		sc.Step(`^the structure grid has the columns `+text+`$`, w.gridHasColumns)
		sc.Step(`^the structure grid has a row with `+text+` and `+text+`$`,
			func(a, b string) error { return w.gridHasRowWith(a, b) })
		sc.Step(`^the structure grid has a row with `+text+`, `+text+` and `+text+`$`,
			func(a, b, c string) error { return w.gridHasRowWith(a, b, c) })
		sc.Step(`^the structure grid has the row `+text+`$`, w.gridHasRow)
		sc.Step(`^I ask the SQLite introspector of "([^"]*)" for the DDL of "([^"]*)"$`, w.sqliteDDL)
		sc.Step(`^the DDL contains `+text+`$`, w.ddlContains)
		for _, add := range structureSteps {
			add(sc, w)
		}
	})
}
