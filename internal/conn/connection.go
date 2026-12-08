// Package conn holds saved connections, connection targets and their resolution into a db.Config.
// A connection never carries a password: it lives in the keyring or is asked for (S-02-01).
package conn

import (
	"fmt"
	"regexp"
	"strconv"
)

// Connection is one entry of connections.toml.
type Connection struct {
	Name            string            `toml:"name"`
	Driver          string            `toml:"driver"` // postgres | mysql | sqlite
	Host            string            `toml:"host,omitempty"`
	Port            int               `toml:"port,omitempty"` // 0 = driver default
	User            string            `toml:"user,omitempty"`
	Database        string            `toml:"database,omitempty"`
	SSLMode         string            `toml:"sslmode,omitempty"`
	Path            string            `toml:"path,omitempty"`
	PasswordCommand string            `toml:"password_command,omitempty"`
	Params          map[string]string `toml:"params,omitempty"`
	ReadOnly        bool              `toml:"read_only,omitempty"`
	Production      bool              `toml:"production,omitempty"`
	Color           string            `toml:"color,omitempty"`
	SSH             map[string]any    `toml:"ssh,omitempty"` // kept as is until phase 5
	Temporary       bool              `toml:"-"`             // from a URL/file target
}

// FieldError is a validation failure tied to one field; Error is the text shown in the UI.
type FieldError struct {
	Field, Msg string
}

func (e *FieldError) Error() string { return e.Msg }

// DefaultPort returns the usual port of a driver, 0 when it has none.
func DefaultPort(driver string) int {
	switch driver {
	case "postgres":
		return 5432
	case "mysql":
		return 3306
	}
	return 0
}

// Target is the short text shown for a connection: user@host:port/database or the file path.
func (c Connection) Target() string {
	if c.Driver == "sqlite" {
		return c.Path
	}
	port := c.Port
	if port == 0 {
		port = DefaultPort(c.Driver)
	}
	s := c.Host + ":" + strconv.Itoa(port)
	if c.User != "" {
		s = c.User + "@" + s
	}
	if c.Database != "" {
		s += "/" + c.Database
	}
	return s
}

// Flags returns the badges of a connection: RO, PROD, RO,PROD or "".
func (c Connection) Flags() string {
	switch {
	case c.ReadOnly && c.Production:
		return "RO,PROD"
	case c.ReadOnly:
		return "RO"
	case c.Production:
		return "PROD"
	}
	return ""
}

var (
	nameRE  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
	colorRE = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)
)

func bad(field, msg string) error { return &FieldError{Field: field, Msg: msg} }

// Validate checks a connection and returns a *FieldError for the first invalid field.
func Validate(c Connection) error {
	if c.Name == "" {
		return bad("name", "name is required")
	}
	if !nameRE.MatchString(c.Name) {
		return bad("name", `name must start with a letter or digit and use only letters, digits, ".", "_" or "-" (max 64)`)
	}
	switch c.Driver {
	case "postgres", "mysql":
		if c.Host == "" {
			return bad("host", "host is required")
		}
		if c.Port < 0 || c.Port > 65535 {
			return bad("port", "port must be a number from 1 to 65535")
		}
	case "sqlite":
		if c.Path == "" {
			return bad("path", "file is required")
		}
	default:
		return bad("driver", "driver must be postgres, mysql or sqlite")
	}
	if c.Color != "" && !colorRE.MatchString(c.Color) {
		return bad("color", "color must be #RRGGBB")
	}
	return nil
}

// clone copies a connection so callers cannot alias the store's maps.
func (c Connection) clone() Connection {
	if c.Params != nil {
		p := make(map[string]string, len(c.Params))
		for k, v := range c.Params {
			p[k] = v
		}
		c.Params = p
	}
	if c.SSH != nil {
		s := make(map[string]any, len(c.SSH))
		for k, v := range c.SSH {
			s[k] = v
		}
		c.SSH = s
	}
	return c
}

func unknownConnection(name string) error {
	return fmt.Errorf("%w %q", ErrUnknownConnection, name)
}
