package db_test

import (
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const modPath = "github.com/allanmedeiros71/vanitas/"

var forbidden = []string{
	modPath + "internal/db/postgres",
	modPath + "internal/db/mysql",
	modPath + "internal/db/sqlite",
}

// forbiddenImports returns "file: import" for each concrete-driver import (blank ones included)
// in the .go files under root.
func forbiddenImports(t *testing.T, root string) []string {
	t.Helper()
	var bad []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") {
			return nil
		}
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, imp := range f.Imports {
			p, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				return err
			}
			for _, fb := range forbidden {
				if p == fb || strings.HasPrefix(p, fb+"/") {
					bad = append(bad, path+": "+p)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return bad
}

func TestUIAndAppDoNotImportConcreteDrivers(t *testing.T) {
	for _, dir := range []string{"../ui", "../app"} {
		if bad := forbiddenImports(t, dir); len(bad) > 0 {
			t.Errorf("forbidden driver imports: %v", bad)
		}
	}
}

func TestImportCheckerDetectsBlankImport(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	src := "package x\n\nimport _ \"" + modPath + "internal/db/sqlite\"\n"
	if err := os.WriteFile(filepath.Join(dir, "bad.go"), []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	ok := "package x\n\nimport _ \"" + modPath + "internal/db\"\n"
	if err := os.WriteFile(filepath.Join(dir, "ok.go"), []byte(ok), 0o600); err != nil {
		t.Fatal(err)
	}
	bad := forbiddenImports(t, dir)
	if len(bad) != 1 || !strings.Contains(bad[0], "bad.go") {
		t.Errorf("checker result = %v", bad)
	}
}
