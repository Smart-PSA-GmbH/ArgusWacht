// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

// Package users manages the local console accounts shared by the server and CLI.
package users

import (
	"crypto/rand"
	"database/sql"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"runtime"

	_ "modernc.org/sqlite"
)

const (
	Owner  = "owner"
	Admin  = "admin"
	Viewer = "viewer"
)

var (
	ErrCredentials = errors.New("Benutzername oder Passwort ist falsch")
	ErrForbidden   = errors.New("Keine Berechtigung für diese Änderung")
	ErrStorage     = errors.New("Benutzerverwaltung nicht verfügbar. Datenbank und private Dateirechte prüfen")
)

type User struct {
	Username string `json:"username"`
	Role     string `json:"role"`
	Disabled bool   `json:"disabled"`
	Version  string `json:"-"`
}

type Change struct {
	Operation       string `json:"operation"`
	Username        string `json:"username"`
	Password        string `json:"password"`
	CurrentPassword string `json:"current_password"`
	Role            string `json:"role"`
}

type Store struct {
	db          *sql.DB
	devicesPath string
}

const database = "users.sqlite"

const table = `CREATE TABLE users (
 username TEXT COLLATE NOCASE PRIMARY KEY NOT NULL,
 role TEXT NOT NULL CHECK(role IN ('owner','admin','viewer')),
 disabled INTEGER NOT NULL DEFAULT 0 CHECK(disabled IN (0,1) AND (role!='owner' OR disabled=0)),
 version TEXT NOT NULL CHECK(length(version)=26),
 salt BLOB NOT NULL CHECK(length(salt)=16),
 digest BLOB NOT NULL CHECK(length(digest)=32)
) STRICT`

const ownerIndex = `CREATE UNIQUE INDEX users_owner ON users(role) WHERE role='owner'`

// Open publishes an initialized private directory in one rename. An existing
// directory is never a bootstrap request, even if its database is missing.
func Open(dir, owner, initialPassword string) (*Store, error) {
	return open(dir, owner, initialPassword, false)
}

// OpenPending only creates a new database. Reopening an existing installation
// uses Open so a second installer cannot publish a different setup code.
func OpenPending(dir, owner, code string) (*Store, error) {
	return open(dir, owner, code, true)
}

func open(dir, owner, initialPassword string, pending bool) (*Store, error) {
	if dir == "" {
		return nil, ErrStorage
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return nil, ErrStorage
	}
	parent := filepath.Dir(dir)
	info, err := os.Lstat(parent)
	if err != nil || !info.IsDir() || runtime.GOOS != "windows" && info.Mode().Perm()&0022 != 0 {
		return nil, ErrStorage
	}
	if _, err := os.Lstat(dir); errors.Is(err, os.ErrNotExist) {
		// Older installations used a minimum of 16 bytes.
		if !ValidUsername(owner) || len(initialPassword) < 16 || len(initialPassword) > 1024 {
			return nil, ErrCredentials
		}
		if err := bootstrap(dir, owner, initialPassword, pending); err != nil {
			return nil, ErrStorage
		}
	} else if pending {
		return nil, ErrStorage
	}
	info, err = os.Lstat(dir)
	if err != nil || !info.IsDir() || runtime.GOOS != "windows" && info.Mode().Perm() != 0700 {
		return nil, ErrStorage
	}
	path := filepath.Join(dir, database)
	for _, suffix := range []string{"", "-journal", "-wal", "-shm"} {
		info, err := os.Lstat(path + suffix)
		if suffix != "" && errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil || !info.Mode().IsRegular() || runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
			return nil, ErrStorage
		}
	}
	db, err := connect(path)
	if err != nil {
		return nil, ErrStorage
	}
	s := &Store{db: db, devicesPath: filepath.Join(dir, "app-devices.json")}
	if !s.valid() {
		db.Close()
		return nil, ErrStorage
	}
	return s, nil
}

func connect(path string) (*sql.DB, error) {
	path = filepath.ToSlash(path)
	if runtime.GOOS == "windows" {
		path = "/" + path
	}
	// BEGIN IMMEDIATE serializes validation and mutation across processes.
	// mode=rw prevents a reconnect from silently creating an empty database.
	uri := url.URL{Scheme: "file", Path: path, RawQuery: "mode=rw&_txlock=immediate&_pragma=busy_timeout(5000)&_pragma=synchronous(FULL)&_pragma=secure_delete(ON)&_pragma=trusted_schema(OFF)"}
	db, err := sql.Open("sqlite", uri.String())
	if err == nil {
		db.SetMaxOpenConns(1)
	}
	return db, err
}

func bootstrap(dir, owner, password string, pending bool) error {
	tmp, err := os.MkdirTemp(filepath.Dir(dir), ".users-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	path := filepath.Join(tmp, database)
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	db, err := connect(path)
	if err != nil {
		return err
	}
	s := &Store{db: db}
	err = s.update(func(tx *sql.Tx) error {
		if _, err := tx.Exec(table + ";" + ownerIndex + ";PRAGMA user_version=1"); err != nil {
			return ErrStorage
		}
		if pending {
			return prepareOwner(tx, owner, password)
		}
		return insert(tx, owner, Owner, password)
	})
	if err := errors.Join(err, s.Close()); err != nil {
		return err
	}
	if err := os.Rename(tmp, dir); err != nil && (pending || !errors.Is(err, os.ErrExist)) {
		return err
	}
	// A concurrent initializer may have won. Open verifies the winner.
	return nil
}

func (s *Store) valid() bool {
	var integrity string
	var schemaOK bool
	if s.db.QueryRow("PRAGMA integrity_check").Scan(&integrity) != nil || integrity != "ok" ||
		s.db.QueryRow(`SELECT (SELECT user_version FROM pragma_user_version)=1
 AND (SELECT count(*) FROM sqlite_schema WHERE sql IS NOT NULL)=2
 AND (SELECT sql FROM sqlite_schema WHERE name='users')=?
 AND (SELECT sql FROM sqlite_schema WHERE name='users_owner')=?
 AND (SELECT count(*) FROM users WHERE role='owner')=1`, table, ownerIndex).Scan(&schemaOK) != nil || !schemaOK {
		return false
	}
	if _, err := s.PendingOwner(); err != nil {
		return false
	}
	_, err := s.List()
	return err == nil
}

func (s *Store) Close() error {
	if s.db.Close() != nil {
		return ErrStorage
	}
	return nil
}

// ValidUsername restricts names to the ASCII case folding supported by SQLite NOCASE.
func ValidUsername(name string) bool {
	if len(name) < 1 || len(name) > 64 {
		return false
	}
	for i, r := range name {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || i > 0 && (r == '.' || r == '-' || r == '_') {
			continue
		}
		return false
	}
	return true
}

type querier interface {
	QueryRow(string, ...any) *sql.Row
}

const publicColumns = "username,role,disabled,version"

func lookup(q querier, username string) (User, error) {
	if !ValidUsername(username) {
		return User{}, ErrCredentials
	}
	var u User
	err := q.QueryRow("SELECT "+publicColumns+" FROM users WHERE username=?", username).Scan(&u.Username, &u.Role, &u.Disabled, &u.Version)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrCredentials
	}
	if err != nil {
		return User{}, ErrStorage
	}
	return u, nil
}

func (s *Store) Lookup(username string) (User, error) {
	return lookup(s.db, username)
}

func (s *Store) List() ([]User, error) {
	rows, err := s.db.Query("SELECT " + publicColumns + " FROM users ORDER BY username")
	if err != nil {
		return nil, ErrStorage
	}
	defer rows.Close()
	var out []User
	for rows.Next() {
		var u User
		if rows.Scan(&u.Username, &u.Role, &u.Disabled, &u.Version) != nil || !ValidUsername(u.Username) {
			return nil, ErrStorage
		}
		out = append(out, u)
	}
	if rows.Err() != nil {
		return nil, ErrStorage
	}
	return out, nil
}

func insert(tx *sql.Tx, username, role, password string) error {
	salt, digest := newPassword(password)
	return mutate(tx, "INSERT INTO users(username,role,version,salt,digest) VALUES(?,?,?,?,?)", username, role, rand.Text(), salt, digest)
}
