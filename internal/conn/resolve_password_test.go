package conn

import (
	"context"
	"errors"
	"testing"
)

// memSecrets is an in-memory Secrets for resolution tests.
type memSecrets map[string]string

func (m memSecrets) Get(n string) (string, error) {
	if v, ok := m[n]; ok {
		return v, nil
	}
	return "", ErrSecretNotFound
}
func (m memSecrets) Set(n, p string) error { m[n] = p; return nil }
func (m memSecrets) Delete(n string) error { delete(m, n); return nil }

type brokenSecrets struct{ memSecrets }

func (brokenSecrets) Get(string) (string, error) { return "", ErrKeyringUnavailable }

func TestResolveKeyringPassword(t *testing.T) {
	t.Parallel()
	c := Connection{Name: "c", Driver: "postgres", Host: "h"}
	res, err := Resolver{Secrets: memSecrets{"c": "kr"}}.Resolve(context.Background(), c)
	if err != nil || res.Config.Password != "kr" || !res.PasswordKnown {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestResolveNoPasswordAvailable(t *testing.T) {
	t.Parallel()
	c := Connection{Name: "c", Driver: "postgres", Host: "h"}
	for name, sec := range map[string]Secrets{"nil": nil, "empty": memSecrets{}, "broken": brokenSecrets{}} {
		res, err := Resolver{Secrets: sec}.Resolve(context.Background(), c)
		if err != nil || res.PasswordKnown || res.Config.Password != "" {
			t.Errorf("%s: %+v %v", name, res, err)
		}
	}
}

func TestResolveSQLiteNeverAsks(t *testing.T) {
	t.Parallel()
	c := Connection{Name: "c", Driver: "sqlite", Path: "x.db"}
	res, err := Resolver{Secrets: memSecrets{"c": "kr"}}.Resolve(context.Background(), c)
	if err != nil || !res.PasswordKnown || res.Config.Password != "" {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestResolveTemporarySkipsKeyring(t *testing.T) {
	t.Parallel()
	c := Connection{Name: "postgres://u:***@h/db", Driver: "postgres", Host: "h", Temporary: true}
	res, err := Resolver{Secrets: memSecrets{c.Name: "kr"}}.Resolve(context.Background(), c)
	if err != nil || res.PasswordKnown {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestResolveTargetPasswordBeatsKeyring(t *testing.T) {
	t.Parallel()
	tg := Target{Conn: Connection{Name: "c", Driver: "postgres", Host: "h"}, Password: "url"}
	res, err := Resolver{Secrets: memSecrets{"c": "kr"}}.ResolveTarget(context.Background(), tg)
	if err != nil || res.Config.Password != "url" || !res.PasswordKnown {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestResolveTargetPropagatesError(t *testing.T) {
	t.Parallel()
	tg := Target{Conn: Connection{Name: "c", Driver: "postgres", Host: "${NOPE_VAR}"}}
	_, err := Resolver{LookupEnv: func(string) (string, bool) { return "", false }}.ResolveTarget(context.Background(), tg)
	if err == nil {
		t.Fatal("no error")
	}
	if errors.Is(err, ErrSecretNotFound) {
		t.Fatalf("wrong error %v", err)
	}
}
