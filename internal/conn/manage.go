package conn

import "errors"

const (
	warnNotSaved   = "keyring unavailable: the password was not saved and will be asked when connecting"
	warnNotRemoved = "keyring unavailable: the stored password could not be removed"
)

// SaveConnection adds (oldName == "") or updates a connection and writes the file. The password
// goes only to the secret store; when it is unavailable the connection is still saved and the
// warning says the password will be asked (S-02-06).
func SaveConnection(s *Store, sec Secrets, oldName string, c Connection, password string) (string, error) {
	var err error
	if oldName == "" {
		err = s.Add(c)
	} else {
		err = s.Update(oldName, c)
	}
	if err != nil {
		return "", err
	}
	if err := s.Save(); err != nil {
		return "", err
	}
	unavailable := false
	if oldName != "" && oldName != c.Name {
		unavailable = moveSecret(sec, oldName, c.Name)
	}
	if password != "" {
		if err := sec.Set(c.Name, password); err != nil {
			unavailable = true
		}
	}
	if unavailable {
		return warnNotSaved, nil
	}
	return "", nil
}

// moveSecret renames the stored password; it reports whether the keyring was unavailable.
func moveSecret(sec Secrets, from, to string) bool {
	pw, err := sec.Get(from)
	if errors.Is(err, ErrSecretNotFound) {
		return false
	}
	if err != nil {
		return true
	}
	if err := sec.Set(to, pw); err != nil {
		return true
	}
	err = sec.Delete(from)
	return err != nil && !errors.Is(err, ErrSecretNotFound)
}

// DeleteConnection removes a connection, its entry in the file and its stored password.
func DeleteConnection(s *Store, sec Secrets, name string) (string, error) {
	if err := s.Remove(name); err != nil {
		return "", err
	}
	if err := s.Save(); err != nil {
		return "", err
	}
	if err := sec.Delete(name); err != nil && !errors.Is(err, ErrSecretNotFound) {
		return warnNotRemoved, nil
	}
	return "", nil
}
