package conn

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"reflect"
	"sort"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/allanmedeiros71/vanitas/internal/config"
)

// ErrUnknownConnection is returned (wrapped) when a connection name is not in the store.
var ErrUnknownConnection = errors.New("unknown connection")

const fileName = "connections.toml"

// Store is the in-memory copy of connections.toml, in file order.
type Store struct {
	path  string
	conns []Connection
}

type fileDoc struct {
	Connection []Connection `toml:"connection"`
}

// knownKeys are the TOML keys of Connection, read from its tags.
func knownKeys() map[string]bool {
	t := reflect.TypeOf(Connection{})
	keys := map[string]bool{}
	for i := 0; i < t.NumField(); i++ {
		tag, _, _ := strings.Cut(t.Field(i).Tag.Get("toml"), ",")
		if tag != "" && tag != "-" {
			keys[tag] = true
		}
	}
	return keys
}

// Load reads path. A missing file gives an empty store. The strings are non-fatal warnings.
func Load(path string) (*Store, []string, error) {
	s := &Store{path: path}
	data, err := os.ReadFile(path) // #nosec G304 -- the user's own configuration file
	if errors.Is(err, os.ErrNotExist) {
		return s, nil, nil
	}
	if err != nil {
		return nil, nil, fmt.Errorf("%s: %w", fileName, err)
	}
	var doc fileDoc
	md, err := toml.Decode(string(data), &doc)
	if err != nil {
		var pe toml.ParseError
		if errors.As(err, &pe) {
			return nil, nil, fmt.Errorf("%s: line %d: %s", fileName, pe.Position.Line, pe.Message)
		}
		return nil, nil, fmt.Errorf("%s: %w", fileName, err)
	}
	seen := map[string]bool{}
	for _, c := range doc.Connection {
		if err := Validate(c); err != nil {
			return nil, nil, fmt.Errorf("%s: connection %q: %w", fileName, c.Name, err)
		}
		if seen[c.Name] {
			return nil, nil, fmt.Errorf("%s: duplicate connection name %q", fileName, c.Name)
		}
		seen[c.Name] = true
		s.conns = append(s.conns, c.clone())
	}
	var warnings []string
	if len(md.Undecoded()) > 0 {
		warnings = unknownKeyWarnings(string(data))
	}
	return s, warnings, nil
}

// unknownKeyWarnings re-reads the entries as plain maps to name the connection of each stray key.
func unknownKeyWarnings(data string) []string {
	var raw struct {
		Connection []map[string]any `toml:"connection"`
	}
	if _, err := toml.Decode(data, &raw); err != nil {
		return nil
	}
	known := knownKeys()
	var out []string
	for _, e := range raw.Connection {
		name, _ := e["name"].(string)
		var extra []string
		for k := range e {
			if !known[k] {
				extra = append(extra, k)
			}
		}
		sort.Strings(extra)
		for _, k := range extra {
			out = append(out, fmt.Sprintf("%s: connection %q: unknown key %q ignored", fileName, name, k))
		}
	}
	return out
}

// List returns copies of the connections in file order.
func (s *Store) List() []Connection {
	out := make([]Connection, len(s.conns))
	for i, c := range s.conns {
		out[i] = c.clone()
	}
	return out
}

func (s *Store) index(name string) int {
	for i, c := range s.conns {
		if c.Name == name {
			return i
		}
	}
	return -1
}

// Get returns a copy of the named connection.
func (s *Store) Get(name string) (Connection, bool) {
	i := s.index(name)
	if i < 0 {
		return Connection{}, false
	}
	return s.conns[i].clone(), true
}

// Lookup is Get with ErrUnknownConnection for a missing name.
func (s *Store) Lookup(name string) (Connection, error) {
	c, ok := s.Get(name)
	if !ok {
		return Connection{}, unknownConnection(name)
	}
	return c, nil
}

func (s *Store) check(c Connection, ignore int) error {
	if err := Validate(c); err != nil {
		return err
	}
	if i := s.index(c.Name); i >= 0 && i != ignore {
		return bad("name", fmt.Sprintf("a connection named %q already exists", c.Name))
	}
	return nil
}

// Add validates and appends a connection.
func (s *Store) Add(c Connection) error {
	if err := s.check(c, -1); err != nil {
		return err
	}
	s.conns = append(s.conns, c.clone())
	return nil
}

// Update replaces the connection oldName, which may rename it.
func (s *Store) Update(oldName string, c Connection) error {
	i := s.index(oldName)
	if i < 0 {
		return unknownConnection(oldName)
	}
	if err := s.check(c, i); err != nil {
		return err
	}
	s.conns[i] = c.clone()
	return nil
}

// Remove deletes the named connection.
func (s *Store) Remove(name string) error {
	i := s.index(name)
	if i < 0 {
		return unknownConnection(name)
	}
	s.conns = append(s.conns[:i], s.conns[i+1:]...)
	return nil
}

// Save writes the connections atomically with mode 0600.
func (s *Store) Save() error {
	var buf bytes.Buffer
	if err := toml.NewEncoder(&buf).Encode(fileDoc{Connection: s.conns}); err != nil {
		return fmt.Errorf("%s: %w", fileName, err)
	}
	return config.WriteFileAtomic(s.path, buf.Bytes(), 0o600)
}
