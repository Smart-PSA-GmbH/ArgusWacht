// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package users

import (
	"crypto/rand"
	"database/sql"
	"errors"
	"strings"
)

var (
	errUsername = errors.New("Benutzername mit 1 bis 64 Zeichen wählen. Erlaubt sind A–Z, a–z, 0–9 sowie nach dem ersten Zeichen Punkt, Unterstrich und Bindestrich")
	errChange   = errors.New("Angaben zur Benutzeränderung prüfen")
	errMissing  = errors.New("Dieses Benutzerkonto existiert nicht")
)

func (s *Store) update(fn func(*sql.Tx) error) error {
	return s.transaction(func(tx *sql.Tx) error {
		if err := fn(tx); err != nil {
			return err
		}
		s.pruneAppDevices(tx)
		return nil
	})
}

func (s *Store) transaction(fn func(*sql.Tx) error) error {
	tx, err := s.db.Begin()
	if err != nil {
		return ErrStorage
	}
	defer tx.Rollback()
	if err := fn(tx); err != nil {
		return err
	}
	if tx.Commit() != nil {
		return ErrStorage
	}
	return nil
}

func mutate(tx *sql.Tx, query string, args ...any) error {
	result, err := tx.Exec(query, args...)
	if err != nil {
		return ErrStorage
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		return ErrStorage
	}
	return nil
}

func setPassword(tx *sql.Tx, username, password string) error {
	if !validPassword(password) {
		return errPassword
	}
	salt, digest := newPassword(password)
	return mutate(tx, "UPDATE users SET salt=?,digest=?,version=? WHERE username=?", salt, digest, rand.Text(), username)
}

// ResetTarget resolves an optional name for the local terminal prompt.
// The owner may have a custom login chosen during installation.
func (s *Store) ResetTarget(username string) (User, error) {
	if username == "" {
		if s.db.QueryRow("SELECT username FROM users WHERE role='owner'").Scan(&username) != nil {
			return User{}, ErrStorage
		}
	}
	u, err := s.Lookup(username)
	if err == ErrCredentials {
		return User{}, errMissing
	}
	return u, err
}

// ResetPassword is exclusively for the local CLI. Abort if the selected
// account changed or was replaced while the operator typed the new password.
func (s *Store) ResetPassword(target User, password string) error {
	return s.update(func(tx *sql.Tx) error {
		current, err := lookup(tx, target.Username)
		if err == ErrStorage {
			return err
		}
		if err != nil || current != target {
			return errors.New("Das Benutzerkonto hat sich geändert. Bitte den Reset erneut starten")
		}
		if current.Role == Owner {
			state, err := setupState(tx)
			if err != nil {
				return err
			}
			if state == setupPending {
				same, err := matchesCode(tx, current.Username, password)
				if err != nil {
					return err
				}
				if same {
					return errCodeReuse
				}
			}
			return setOwnerPassword(tx, current.Username, password)
		}
		return setPassword(tx, current.Username, password)
	})
}

func (s *Store) Apply(actor User, change Change) error {
	return s.update(func(tx *sql.Tx) error {
		state, err := setupState(tx)
		if err != nil {
			return err
		}
		if state == setupPending {
			return ErrForbidden
		}
		current, err := lookup(tx, actor.Username)
		if err == ErrStorage {
			return err
		}
		if err != nil || current.Disabled || actor != current {
			return ErrForbidden
		}
		if change.Operation == "password" {
			if !ValidUsername(change.Username) || !strings.EqualFold(current.Username, change.Username) {
				return ErrForbidden
			}
			if change.Role != "" {
				return errChange
			}
			if _, err := verify(tx, current.Username, change.CurrentPassword); err != nil {
				return err
			}
			if current.Role == Owner {
				return setOwnerPassword(tx, current.Username, change.Password)
			}
			return setPassword(tx, current.Username, change.Password)
		}
		if current.Role != Owner {
			return ErrForbidden
		}
		return manage(tx, change)
	})
}

func manage(tx *sql.Tx, c Change) error {
	if !ValidUsername(c.Username) {
		return errUsername
	}
	if c.CurrentPassword != "" || c.Operation != "create" && c.Operation != "reset" && c.Password != "" {
		return errChange
	}
	if c.Operation == "create" || c.Operation == "role" {
		if c.Role != Admin && c.Role != Viewer {
			return ErrForbidden
		}
	} else if c.Role != "" {
		return errChange
	}
	target, err := lookup(tx, c.Username)
	if err == ErrStorage {
		return err
	}
	if target.Role == Owner {
		return ErrForbidden
	}
	if c.Operation == "create" {
		if err == nil {
			return errors.New("Dieser Benutzername ist bereits vergeben")
		}
		if !validPassword(c.Password) {
			return errPassword
		}
		return insert(tx, c.Username, c.Role, c.Password)
	}
	if err != nil {
		return errMissing
	}
	switch c.Operation {
	case "disable", "enable":
		return mutate(tx, "UPDATE users SET disabled=?,version=? WHERE username=?", c.Operation == "disable", rand.Text(), target.Username)
	case "role":
		return mutate(tx, "UPDATE users SET role=?,version=? WHERE username=?", c.Role, rand.Text(), target.Username)
	case "delete":
		return mutate(tx, "DELETE FROM users WHERE username=?", target.Username)
	case "reset":
		return setPassword(tx, target.Username, c.Password)
	default:
		return errChange
	}
}
