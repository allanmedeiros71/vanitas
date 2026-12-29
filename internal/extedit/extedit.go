// Package extedit edits a text in the user's own editor through a private temporary file (D-68).
// It logs nothing: the text, the path and the command are the user's.
package extedit

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"github.com/allanmedeiros71/vanitas/internal/sqlfile"
)

// fileName is fixed, so nothing of the text reaches the path the shell gets (S-05-01).
const fileName = "query.sql"

// Resolve is the editor command: VANITAS_EDITOR, the setting, EDITOR, VISUAL, else the editor of
// the system. Blank values are skipped.
func Resolve(getenv func(string) string, setting, goos string) string {
	for _, c := range []string{getenv("VANITAS_EDITOR"), setting, getenv("EDITOR"), getenv("VISUAL")} {
		if strings.TrimSpace(c) != "" {
			return c
		}
	}
	if goos == "windows" {
		return "notepad"
	}
	return "vi"
}

// Prepare writes text to a new file that only the user can read, in a directory of its own.
func Prepare(text string) (string, error) {
	dir, err := os.MkdirTemp("", "vanitas-*")
	if err != nil {
		return "", err
	}
	path := filepath.Join(dir, fileName)
	if err := writeNew(path, text); err != nil {
		Remove(path)
		return "", err
	}
	return path, nil
}

func writeNew(path, text string) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) // #nosec G304 -- a fixed name in a directory just created
	if err != nil {
		return err
	}
	_, err = f.WriteString(text)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// Result is what came back from the editor.
type Result struct {
	Text    string
	Changed bool
	Err     error  // of the run or of the reload
	Kept    string // the path left on disk because it could not be reloaded
}

// Finish reads what the editor left at path, which held original. A failed run removes the
// temporary directory; a result that cannot be read keeps it. After a success the file stays until
// the caller has used the text and calls Remove.
func Finish(ctx context.Context, path, original string, runErr error) Result {
	if runErr != nil {
		Remove(path)
		return Result{Err: runErr}
	}
	text, err := sqlfile.Read(ctx, path)
	if err != nil {
		return Result{Err: err, Kept: path}
	}
	// many editors end the last line by themselves
	if !strings.HasSuffix(original, "\n") && text == original+"\n" {
		text = original
	}
	return Result{Text: text, Changed: text != original}
}

// Remove removes the temporary directory of path, best effort.
func Remove(path string) { _ = os.RemoveAll(filepath.Dir(path)) }
