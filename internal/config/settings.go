package config

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
)

// Duration is a time.Duration that reads and writes as a string such as "30s".
type Duration struct{ time.Duration }

// String formats the duration like time.Duration.
func (d Duration) String() string { return d.Duration.String() }

// MarshalText implements encoding.TextMarshaler.
func (d Duration) MarshalText() ([]byte, error) { return []byte(d.String()), nil }

// UnmarshalText implements encoding.TextUnmarshaler.
func (d *Duration) UnmarshalText(b []byte) error {
	v, err := time.ParseDuration(string(b))
	if err != nil {
		return err
	}
	d.Duration = v
	return nil
}

// Settings is the content of settings.toml.
type Settings struct {
	Theme          string            `toml:"theme"`
	VimMode        bool              `toml:"vim_mode"`
	PageSize       int               `toml:"page_size"`
	MaxColumnWidth int               `toml:"max_column_width"`
	QueryTimeout   Duration          `toml:"query_timeout"`
	Zebra          bool              `toml:"zebra"`
	FKDisplay      bool              `toml:"fk_display"`
	Mouse          bool              `toml:"mouse"`
	History        bool              `toml:"history"`
	HistoryLimit   int               `toml:"history_limit"`
	ExternalEditor string            `toml:"external_editor"`
	DisplayColumns map[string]string `toml:"display_columns"`
	ThemeOverrides map[string]string `toml:"theme_overrides"`
}

// DefaultSettings returns the settings used when settings.toml is absent or partial.
func DefaultSettings() Settings {
	return Settings{
		Theme:          "vanitas",
		VimMode:        true,
		PageSize:       500,
		MaxColumnWidth: 40,
		Zebra:          true,
		FKDisplay:      true,
		Mouse:          true,
		History:        true,
		HistoryLimit:   1000,
		DisplayColumns: map[string]string{},
		ThemeOverrides: map[string]string{},
	}
}

const (
	maxPageSize     = 100000
	maxHistoryLimit = 100000
)

// fileSettings shadows query_timeout with a string so the error can name the bad value, and
// history and history_limit with any so a wrong type is reported with its line.
type fileSettings struct {
	Settings
	QueryTimeout *string `toml:"query_timeout"`
	History      any     `toml:"history"`
	HistoryLimit any     `toml:"history_limit"`
}

// keyLine returns the 1-based line of the first top-level assignment of key, or 0.
func keyLine(data []byte, key string) int {
	for i, line := range strings.Split(string(data), "\n") {
		t := strings.TrimLeft(line, " \t")
		if strings.HasPrefix(t, "[") {
			return 0
		}
		if rest, ok := strings.CutPrefix(t, key); ok && strings.HasPrefix(strings.TrimLeft(rest, " \t"), "=") {
			return i + 1
		}
	}
	return 0
}

// fileError prefixes msg with the file name and, when known, the line of key.
func fileError(base string, data []byte, key, msg string) error {
	if n := keyLine(data, key); n > 0 {
		return fmt.Errorf("%s:%d: %s", base, n, msg)
	}
	return fmt.Errorf("%s: %s", base, msg)
}

// applyHistory validates the shadowed history keys and stores them in s.
func applyHistory(s *Settings, fs fileSettings, base string, data []byte) error {
	if fs.History != nil {
		b, ok := fs.History.(bool)
		if !ok {
			return fileError(base, data, "history", "history must be true or false")
		}
		s.History = b
	}
	if fs.HistoryLimit != nil {
		n, ok := fs.HistoryLimit.(int64)
		if !ok {
			return fileError(base, data, "history_limit",
				fmt.Sprintf("history_limit must be between 0 and %d, got %q", maxHistoryLimit, fmt.Sprint(fs.HistoryLimit)))
		}
		if n < 0 || n > maxHistoryLimit {
			return fileError(base, data, "history_limit",
				fmt.Sprintf("history_limit must be between 0 and %d, got %d", maxHistoryLimit, n))
		}
		s.HistoryLimit = int(n)
	}
	return nil
}

// applyShadowed validates the keys decoded through fileSettings and stores them in s.
func applyShadowed(s *Settings, fs fileSettings, base string, data []byte) error {
	if err := applyHistory(s, fs, base, data); err != nil {
		return err
	}
	if fs.QueryTimeout != nil {
		var d Duration
		if err := d.UnmarshalText([]byte(*fs.QueryTimeout)); err != nil || d.Duration < 0 {
			return fmt.Errorf("%s: invalid query_timeout %q", base, *fs.QueryTimeout)
		}
		s.QueryTimeout = d
	}
	return nil
}

// LoadSettings reads path. A missing file gives the defaults. The second result lists warnings.
func LoadSettings(path string) (Settings, []string, error) {
	base := filepath.Base(path)
	data, err := os.ReadFile(filepath.Clean(path))
	if errors.Is(err, os.ErrNotExist) {
		return DefaultSettings(), nil, nil
	}
	if err != nil {
		return Settings{}, nil, fmt.Errorf("%s: %w", base, err)
	}
	fs := fileSettings{Settings: DefaultSettings()}
	md, err := toml.NewDecoder(bytes.NewReader(data)).Decode(&fs)
	if err != nil {
		return Settings{}, nil, fmt.Errorf("%s: %w", base, err)
	}
	s := fs.Settings
	if err := applyShadowed(&s, fs, base, data); err != nil {
		return Settings{}, nil, err
	}
	if s.PageSize < 1 || s.PageSize > maxPageSize {
		return Settings{}, nil, fmt.Errorf("%s: page_size must be between 1 and %d, got %d", base, maxPageSize, s.PageSize)
	}
	if s.MaxColumnWidth < 4 || s.MaxColumnWidth > 500 {
		return Settings{}, nil, fmt.Errorf("%s: max_column_width must be between 4 and 500, got %d", base, s.MaxColumnWidth)
	}
	var warnings []string
	und := md.Undecoded()
	for i, k := range und {
		// A table is reported through its leaf keys only.
		if i+1 < len(und) && len(und[i+1]) > len(k) && und[i+1][:len(k)].String() == k.String() {
			continue
		}
		warnings = append(warnings, fmt.Sprintf("%s: unknown key %q", base, k.String()))
	}
	return s, warnings, nil
}

// SaveSettings writes s to path atomically with mode 0600. Comments in an existing file are lost.
func SaveSettings(path string, s Settings) error {
	var buf bytes.Buffer
	if err := toml.NewEncoder(&buf).Encode(s); err != nil {
		return fmt.Errorf("encode settings: %w", err)
	}
	return WriteFileAtomic(path, buf.Bytes(), 0o600)
}
