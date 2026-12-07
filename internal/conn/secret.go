package conn

import (
	"errors"
	"fmt"

	"github.com/zalando/go-keyring"
)

// Errors of the secret store.
var (
	ErrSecretNotFound     = errors.New("secret not found")
	ErrKeyringUnavailable = errors.New("keyring unavailable")
)

// keyringService is the service name of every vanitas entry; the user is the connection name.
const keyringService = "vanitas"

// Secrets stores connection passwords outside connections.toml.
type Secrets interface {
	Get(name string) (string, error)
	Set(name, password string) error
	Delete(name string) error
}

// Keyring is Secrets on top of the OS keyring.
type Keyring struct{}

func keyringErr(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, keyring.ErrNotFound):
		return ErrSecretNotFound
	}
	return fmt.Errorf("%w: %w", ErrKeyringUnavailable, err)
}

// Get returns the stored password, or ErrSecretNotFound.
func (Keyring) Get(name string) (string, error) {
	p, err := keyring.Get(keyringService, name)
	return p, keyringErr(err)
}

// Set stores the password of a connection.
func (Keyring) Set(name, password string) error {
	return keyringErr(keyring.Set(keyringService, name, password))
}

// Delete removes the password of a connection.
func (Keyring) Delete(name string) error {
	return keyringErr(keyring.Delete(keyringService, name))
}
