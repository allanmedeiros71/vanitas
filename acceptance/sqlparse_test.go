package acceptance

import (
	"fmt"
	"strings"
	"testing"

	"github.com/cucumber/godog"

	"github.com/allanmedeiros71/vanitas/internal/sqlparse"
)

type sqlparseWorld struct {
	dialect string
	buffer  string
	stmts   []sqlparse.Statement
	found   sqlparse.Statement
	ok      bool
}

func (w *sqlparseWorld) setDialect(d string) error { w.dialect = d; return nil }

func (w *sqlparseWorld) split(doc *godog.DocString) error {
	w.stmts = sqlparse.Split(doc.Content, w.dialect)
	return nil
}

func (w *sqlparseWorld) texts(table *godog.Table) error {
	if len(table.Rows) != len(w.stmts) {
		return fmt.Errorf("got %d statements %+v, want %d", len(w.stmts), w.stmts, len(table.Rows))
	}
	for i, row := range table.Rows {
		want := strings.ReplaceAll(strings.TrimSpace(row.Cells[0].Value), `\n`, "\n")
		if w.stmts[i].Text != want {
			return fmt.Errorf("statement %d = %q, want %q", i+1, w.stmts[i].Text, want)
		}
	}
	return nil
}

func (w *sqlparseWorld) count(n int) error {
	if len(w.stmts) != n {
		return fmt.Errorf("got %d statements, want %d", len(w.stmts), n)
	}
	return nil
}

func (w *sqlparseWorld) statementIs(n int, want string) error {
	if n < 1 || n > len(w.stmts) {
		return fmt.Errorf("no statement %d of %d", n, len(w.stmts))
	}
	if got := w.stmts[n-1].Text; got != want {
		return fmt.Errorf("statement %d = %q, want %q", n, got, want)
	}
	return nil
}

func (w *sqlparseWorld) setBuffer(doc *godog.DocString) error {
	w.buffer = doc.Content
	return nil
}

func (w *sqlparseWorld) ask(line, col int) error {
	w.found, w.ok = sqlparse.At(w.buffer, w.dialect, sqlparse.Offset(w.buffer, line, col))
	return nil
}

func (w *sqlparseWorld) foundIs(want string) error {
	want = strings.ReplaceAll(want, `\n`, "\n")
	if !w.ok || w.found.Text != want {
		return fmt.Errorf("found %q (%v), want %q", w.found.Text, w.ok, want)
	}
	return nil
}

func (w *sqlparseWorld) nothing() error {
	if w.ok {
		return fmt.Errorf("found %q, want nothing", w.found.Text)
	}
	return nil
}

func TestSQLParseFeature(t *testing.T) {
	runFeature(t, "sqlparse", func(sc *godog.ScenarioContext) {
		w := &sqlparseWorld{}
		sc.Step(`^the SQL dialect "([^"]*)"$`, w.setDialect)
		sc.Step(`^I split the SQL:$`, w.split)
		sc.Step(`^the statements are:$`, w.texts)
		sc.Step(`^there are (\d+) statements$`, w.count)
		sc.Step(`^statement (\d+) is "([^"]*)"$`, func(n int, want string) error { return w.statementIs(n, want) })
		sc.Step(`^the buffer:$`, w.setBuffer)
		sc.Step(`^I ask for the statement at line (\d+), column (\d+)$`, w.ask)
		sc.Step(`^the statement found is "([^"]*)"$`, w.foundIs)
		sc.Step(`^no statement is found$`, w.nothing)
	})
}
