package conn

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// Target is a connection parsed from a URL or a SQLite file; Password comes from the URL.
type Target struct {
	Conn     Connection
	Password string
}

var winDriveRE = regexp.MustCompile(`^/[A-Za-z]:`)

// ParseTarget turns a URL or a SQLite file path into a temporary connection.
func ParseTarget(s string) (Target, error) {
	if strings.Contains(s, "://") {
		return parseURL(s)
	}
	lower := strings.ToLower(s)
	for _, ext := range []string{".db", ".sqlite", ".sqlite3"} {
		if strings.HasSuffix(lower, ext) {
			return Target{Conn: Connection{Name: s, Driver: "sqlite", Path: s, Temporary: true}}, nil
		}
	}
	// a mistyped URL may carry a password before its last "@": never echo it (S-02-04)
	if i := strings.LastIndex(s, "@"); i >= 0 {
		s = "***" + s[i:]
	}
	return Target{}, fmt.Errorf("%q is not a URL or a SQLite file (.db, .sqlite, .sqlite3)", s)
}

func parseURL(s string) (Target, error) {
	scheme, rest, _ := strings.Cut(s, "://")
	scheme = strings.ToLower(scheme)
	c := Connection{Name: MaskURL(s), Temporary: true}
	switch scheme {
	case "sqlite":
		c.Driver = "sqlite"
		c.Path = winDriveRE.ReplaceAllStringFunc(rest, func(m string) string { return m[1:] })
		return Target{Conn: c}, nil
	case "postgres", "postgresql":
		c.Driver = "postgres"
	case "mysql", "mariadb":
		c.Driver = "mysql"
	default:
		return Target{}, fmt.Errorf("unsupported URL scheme %q (use postgres, mysql, mariadb or sqlite)", scheme)
	}
	u, err := url.Parse(s)
	if err != nil {
		// url.Error carries the whole URL, password included
		return Target{}, errors.New("invalid URL")
	}
	c.Host = u.Hostname()
	if p := u.Port(); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 65535 {
			return Target{}, errors.New("invalid URL: port must be a number from 1 to 65535")
		}
		c.Port = n
	}
	var password string
	if u.User != nil {
		c.User = u.User.Username()
		password, _ = u.User.Password()
	}
	c.Database = strings.TrimPrefix(u.Path, "/")
	for k, v := range u.Query() {
		if k == "sslmode" {
			c.SSLMode = v[0]
			continue
		}
		if strings.EqualFold(k, "password") {
			// never kept in Params: the file must not hold a password (S-02-01)
			if password == "" {
				password = v[0]
			}
			continue
		}
		if c.Params == nil {
			c.Params = map[string]string{}
		}
		c.Params[k] = v[0]
	}
	return Target{Conn: c, Password: password}, nil
}
