package conn

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/allanmedeiros71/vanitas/internal/db"
)

// Resolver turns saved connections into db.Config; the functions are replaceable in tests.
type Resolver struct {
	LookupEnv func(string) (string, bool) // nil = os.LookupEnv
	HomeDir   func() (string, error)      // nil = os.UserHomeDir
	Secrets   Secrets                     // nil = no keyring lookup
	// CommandTimeout limits password_command; 0 = 30 s.
	CommandTimeout time.Duration
}

const defaultCommandTimeout = 30 * time.Second

// Resolved is a connection ready to open. PasswordKnown is false when the password
// still has to be fetched from the keyring, a command or the user.
type Resolved struct {
	Config        db.Config
	PasswordKnown bool
}

var varNameRE = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// Resolve expands ${VAR} templates (saved connections only), the home directory and the
// driver defaults. The connection itself is never modified, so saving writes the templates.
func (r Resolver) Resolve(ctx context.Context, c Connection) (Resolved, error) {
	return r.resolve(ctx, c, false)
}

func (r Resolver) resolve(ctx context.Context, c Connection, skipPassword bool) (Resolved, error) {
	lookup := r.LookupEnv
	if lookup == nil {
		lookup = os.LookupEnv
	}
	home := r.HomeDir
	if home == nil {
		home = os.UserHomeDir
	}
	c = c.clone()
	if !c.Temporary {
		if err := expandAll(&c, lookup); err != nil {
			return Resolved{}, fmt.Errorf("connection %q: %w", c.Name, err)
		}
	}
	if strings.HasPrefix(c.Path, "~/") {
		h, err := home()
		if err != nil {
			return Resolved{}, fmt.Errorf("connection %q: home directory: %w", c.Name, err)
		}
		c.Path = filepath.Join(h, c.Path[2:])
	}
	if c.Port == 0 {
		c.Port = DefaultPort(c.Driver)
	}
	res := Resolved{
		Config: db.Config{
			Name: c.Name, Driver: c.Driver, Host: c.Host, Port: c.Port, User: c.User,
			Database: c.Database, SSLMode: c.SSLMode, Path: c.Path, Params: c.Params, ReadOnly: c.ReadOnly,
		},
		PasswordKnown: c.Driver == "sqlite",
	}
	if res.PasswordKnown || skipPassword {
		return res, nil
	}
	pw, known, err := r.password(ctx, c)
	if err != nil {
		return Resolved{}, err
	}
	res.Config.Password, res.PasswordKnown = pw, known
	return res, nil
}

// password looks for the password in D-26 order: password_command, then the keyring.
// Not found or an unavailable keyring is not an error: the password is asked instead.
func (r Resolver) password(ctx context.Context, c Connection) (string, bool, error) {
	if c.PasswordCommand != "" {
		timeout := r.CommandTimeout
		if timeout <= 0 {
			timeout = defaultCommandTimeout
		}
		pw, err := runPasswordCommand(ctx, c.Name, c.PasswordCommand, timeout)
		return pw, err == nil, err
	}
	// a temporary target has no saved name, so there is nothing to look up
	if r.Secrets == nil || c.Temporary {
		return "", false, nil
	}
	pw, err := r.Secrets.Get(c.Name)
	if err != nil {
		return "", false, nil
	}
	return pw, true, nil
}

// ResolveTarget resolves a parsed target; the password of the URL wins over every other source.
func (r Resolver) ResolveTarget(ctx context.Context, t Target) (Resolved, error) {
	res, err := r.resolve(ctx, t.Conn, t.Password != "")
	if err != nil {
		return Resolved{}, err
	}
	if t.Password != "" {
		res.Config.Password, res.PasswordKnown = t.Password, true
	}
	return res, nil
}

func expandAll(c *Connection, lookup func(string) (string, bool)) error {
	fields := []*string{&c.Host, &c.User, &c.Database, &c.SSLMode, &c.Path, &c.PasswordCommand}
	for _, f := range fields {
		v, err := expand(*f, lookup)
		if err != nil {
			return err
		}
		*f = v
	}
	for k, v := range c.Params {
		e, err := expand(v, lookup)
		if err != nil {
			return err
		}
		c.Params[k] = e
	}
	return nil
}

// expand handles ${VAR}, ${VAR:-default} and $$ (a literal $). A lone $ stays as it is.
func expand(s string, lookup func(string) (string, bool)) (string, error) {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '$' || i+1 >= len(s) {
			b.WriteByte(s[i])
			continue
		}
		switch s[i+1] {
		case '$':
			b.WriteByte('$')
			i++
		case '{':
			end := strings.IndexByte(s[i:], '}')
			if end < 0 {
				return "", fmt.Errorf("unclosed variable reference in %q", s[i:])
			}
			ref := s[i+2 : i+end]
			name, def, hasDef := strings.Cut(ref, ":-")
			if !varNameRE.MatchString(name) || strings.Contains(def, "${") {
				return "", fmt.Errorf("invalid variable reference %q", s[i:i+end+1])
			}
			v, ok := lookup(name)
			switch {
			case ok:
				b.WriteString(v)
			case hasDef:
				b.WriteString(def)
			default:
				return "", fmt.Errorf("environment variable %s is not set", name)
			}
			i += end
		default:
			b.WriteByte('$')
		}
	}
	return b.String(), nil
}
