// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package users

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"runtime"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"feuerwache.local/monitor/internal/link"
	"feuerwache.local/monitor/internal/policy"
)

const maxAppDevices = 1024

var ErrAppLimit = errors.New("Gerätelimit erreicht. Bitte zuerst eine App-Verbindung entfernen")

const (
	ReadToken  = "read"
	WriteToken = "write"
)

type AppDevice struct {
	Scope     string    `json:"scope,omitempty"`
	Unlimited bool      `json:"unlimited,omitempty"`
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
}

type appSession struct {
	AppDevice
	Username string `json:"username"`
	Version  string `json:"version"`
	Hash     []byte `json:"hash"`
}

func ValidDeviceName(name string) bool {
	return name != "" && utf8.ValidString(name) && utf8.RuneCountInString(name) <= 64 &&
		name == strings.TrimSpace(name) && !strings.ContainsFunc(name, func(r rune) bool { return !unicode.IsPrint(r) })
}

// Keep the strict v1 account schema readable by the previous server on rollback.
// BEGIN IMMEDIATE on users.sqlite serializes device edits and account changes
// across processes. Only the public metadata ever reaches the device list.
func (s *Store) readDevices() ([]appSession, error) {
	info, err := os.Lstat(s.devicesPath)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() > 2<<20 ||
		runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
		return nil, ErrStorage
	}
	raw, err := os.ReadFile(s.devicesPath)
	var sessions []appSession
	if err != nil || policy.DecodeJSON(raw, &sessions) != nil || sessions == nil || len(sessions) > maxAppDevices {
		return nil, ErrStorage
	}
	for _, d := range sessions {
		if len(d.ID) != 26 || !ValidDeviceName(d.Name) || !ValidUsername(d.Username) ||
			len(d.Version) != 26 || len(d.Hash) != sha256.Size || !d.validExpiry() {
			return nil, ErrStorage
		}
	}
	return sessions, nil
}

func (d AppDevice) active(now time.Time) bool {
	return d.Unlimited || now.Before(d.ExpiresAt)
}

func (d AppDevice) validExpiry() bool {
	// Missing or damaged dates must never turn a timed credential into an unlimited one.
	if d.CreatedAt.IsZero() {
		return false
	}
	if d.Unlimited {
		return (d.Scope == ReadToken || d.Scope == WriteToken) && d.ExpiresAt.IsZero()
	}
	span := d.ExpiresAt.Sub(d.CreatedAt)
	if d.Scope == "" {
		return span == 30*24*time.Hour
	}
	return (d.Scope == ReadToken || d.Scope == WriteToken) && span >= 24*time.Hour && span <= 365*24*time.Hour && span%(24*time.Hour) == 0
}

func (s *Store) saveDevices(sessions []appSession) error {
	raw, err := json.Marshal(sessions)
	if err != nil || link.WriteAtomic(s.devicesPath, raw) != nil {
		return ErrStorage
	}
	return nil
}

// An unreadable sidecar must not prevent a password reset or a lockout.
// A stale record cannot authenticate even if physical cleanup fails.
func (s *Store) pruneAppDevices(tx *sql.Tx) {
	if s.devicesPath == "" {
		return
	}
	sessions, err := s.readDevices()
	if err != nil || len(sessions) == 0 {
		return
	}
	now := time.Now()
	keep := slices.DeleteFunc(sessions, func(d appSession) bool {
		u, err := lookup(tx, d.Username)
		return !d.active(now) || err == ErrCredentials || err == nil && (u.Disabled || u.Version != d.Version)
	})
	if len(keep) < len(sessions) {
		_ = s.saveDevices(keep)
	}
}

func appAccount(tx *sql.Tx, actor User) error {
	current, err := lookup(tx, actor.Username)
	if err != nil {
		return err
	}
	if current.Disabled || actor != current {
		return ErrCredentials
	}
	if state, err := setupState(tx); err != nil {
		return err
	} else if state == setupPending {
		return ErrCredentials
	}
	return nil
}

func (s *Store) RegisterApp(actor User, name string, hash [sha256.Size]byte, now time.Time) (AppDevice, error) {
	return s.register(actor, name, hash, now, "", 30)
}

func (s *Store) RegisterToken(actor User, name string, hash [sha256.Size]byte, now time.Time, scope string, days int) (AppDevice, error) {
	if days < 0 || days > 365 || (scope != ReadToken && scope != WriteToken) || scope == WriteToken && actor.Role != Admin && actor.Role != Owner {
		return AppDevice{}, ErrForbidden
	}
	return s.register(actor, name, hash, now, scope, days)
}

func (s *Store) register(actor User, name string, hash [sha256.Size]byte, now time.Time, scope string, days int) (AppDevice, error) {
	var device AppDevice
	if !ValidDeviceName(name) {
		return device, ErrForbidden
	}
	err := s.transaction(func(tx *sql.Tx) error {
		if err := appAccount(tx, actor); err != nil {
			return err
		}
		sessions, err := s.readDevices()
		if err != nil {
			return err
		}
		sessions = slices.DeleteFunc(sessions, func(d appSession) bool { return !d.active(now) })
		count := 0
		for _, d := range sessions {
			if (scope == "") == (d.Scope == "") && d.Username == actor.Username && d.Version == actor.Version {
				count++
			}
			if subtle.ConstantTimeCompare(d.Hash, hash[:]) == 1 {
				return ErrStorage
			}
		}
		if count >= 32 || len(sessions) >= maxAppDevices {
			return ErrAppLimit
		}
		now = now.UTC().Truncate(time.Second)
		device = AppDevice{ID: rand.Text(), Name: name, CreatedAt: now, Unlimited: days == 0, Scope: scope}
		if days > 0 {
			device.ExpiresAt = now.Add(time.Duration(days) * 24 * time.Hour)
		}
		return s.saveDevices(append(sessions, appSession{device, actor.Username, actor.Version, hash[:]}))
	})
	if err != nil {
		return AppDevice{}, err
	}
	return device, nil
}

func (s *Store) AppSession(hash [sha256.Size]byte, now time.Time) (User, string, error) {
	return s.session(hash, now, false)
}

// AlarmDeviceActive validates the account behind an already authenticated
// receiver. A device ID alone never authenticates an API request.
func (s *Store) AlarmDeviceActive(id string, now time.Time) (bool, error) {
	sessions, err := s.readDevices()
	if err != nil {
		return false, err
	}
	for _, d := range sessions {
		if d.ID != id || d.Scope != "" || !d.active(now) {
			continue
		}
		u, err := s.Lookup(d.Username)
		if err == ErrCredentials {
			return false, nil
		}
		return err == nil && !u.Disabled && u.Version == d.Version && u.Username == d.Username &&
			(u.Role == Admin || u.Role == Owner), err
	}
	return false, nil
}

// TokenSession returns the permitted scope, never a device ID.
func (s *Store) TokenSession(hash [sha256.Size]byte, now time.Time) (User, string, error) {
	return s.session(hash, now, true)
}

func (s *Store) session(hash [sha256.Size]byte, now time.Time, token bool) (User, string, error) {
	sessions, err := s.readDevices()
	if err != nil {
		return User{}, "", err
	}
	for _, d := range sessions {
		if (d.Scope != "") != token || subtle.ConstantTimeCompare(d.Hash, hash[:]) != 1 || !d.active(now) {
			continue
		}
		current, err := s.Lookup(d.Username)
		if err != nil {
			return User{}, "", err
		}
		if current.Disabled || current.Version != d.Version || current.Username != d.Username {
			break
		}
		if token {
			return current, d.Scope, nil
		}
		return current, d.ID, nil
	}
	return User{}, "", ErrCredentials
}

func (s *Store) AppDevices(actor User, now time.Time) ([]AppDevice, error) {
	return s.listAccess(actor, now, false)
}
func (s *Store) Tokens(actor User, now time.Time) ([]AppDevice, error) {
	return s.listAccess(actor, now, true)
}
func (s *Store) listAccess(actor User, now time.Time, token bool) ([]AppDevice, error) {
	out := []AppDevice{}
	err := s.transaction(func(tx *sql.Tx) error {
		if err := appAccount(tx, actor); err != nil {
			return err
		}
		sessions, err := s.readDevices()
		if err != nil {
			return err
		}
		for _, d := range sessions {
			if (d.Scope != "") == token && d.Username == actor.Username && d.Version == actor.Version && d.active(now) {
				out = append(out, d.AppDevice)
			}
		}
		return nil
	})
	return out, err
}

func (s *Store) RevokeApp(actor User, id string) error {
	return s.revokeAccess(actor, id, false)
}
func (s *Store) RevokeToken(actor User, id string) error {
	return s.revokeAccess(actor, id, true)
}
func (s *Store) revokeAccess(actor User, id string, token bool) error {
	return s.transaction(func(tx *sql.Tx) error {
		if err := appAccount(tx, actor); err != nil {
			return err
		}
		sessions, err := s.readDevices()
		if err != nil {
			return err
		}
		for i, d := range sessions {
			if (d.Scope != "") == token && d.Username == actor.Username && d.Version == actor.Version && d.ID == id {
				return s.saveDevices(slices.Delete(sessions, i, i+1))
			}
		}
		return ErrForbidden
	})
}
