// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package control

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
)

var errPasswordKey = errors.New("Lokalen Schlüssel für SSH-Passwörter und Dateirechte prüfen")

// initVault runs under the settings lock. Only an explicit password submission
// can create a key. Losing an existing key must never silently replace it.
func (c *Control) initVault(create bool) error {
	if c.vault != nil {
		return nil
	}
	var key []byte
	if c.path != "" {
		path := filepath.Join(filepath.Dir(c.path), "ssh-password.key")
		info, err := os.Lstat(path)
		if errors.Is(err, os.ErrNotExist) && create {
			if err := newPasswordKey(path); err != nil {
				return errPasswordKey
			}
			info, err = os.Lstat(path)
		}
		if err != nil || !info.Mode().IsRegular() || info.Size() != 32 || runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0 {
			return errPasswordKey
		}
		key, err = os.ReadFile(path)
		if err != nil || len(key) != 32 {
			return errPasswordKey
		}
	} else {
		// In-memory settings are used by tests. The demo discards credentials.
		key = make([]byte, 32)
		rand.Read(key)
	}
	defer clear(key)
	block, err := aes.NewCipher(key)
	if err != nil {
		return errPasswordKey
	}
	c.vault, err = cipher.NewGCMWithRandomNonce(block)
	return err
}

func newPasswordKey(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	key := make([]byte, 32)
	defer clear(key)
	rand.Read(key)
	if _, err = f.Write(key); err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		_ = os.Remove(path)
	}
	return err
}

// Bind each encrypted credential to its intended endpoint and account.
func (r Registration) binding() []byte {
	domain := "linux-ssh-v1"
	if r.PublicSSH {
		domain = "linux-ssh-public-v1"
	}
	return []byte(fmt.Sprintf("%s\x00%s\x00%s\x00%d\x00%s\x00%s", domain, r.Name, r.Address, r.Port, r.Account, r.Fingerprint))
}

func (c *Control) unseal(s managed) ([]byte, error) {
	secret, err := c.vault.Open(nil, nil, s.SealedPassword, s.binding())
	if err != nil || len(secret) == 0 {
		return nil, errors.New("SSH-Passwort konnte nicht geladen werden. Schlüssel und Serverkonfiguration prüfen.")
	}
	return secret, nil
}

func (c *Control) setPassword(s *managed, old managed, input *string, revision int) error {
	s.LoginRevision = revision
	if input == nil || *input == "" {
		// An unconfirmed entry can still be marked public without losing
		// its password. Never transfer an already pinned credential.
		if !old.PasswordPending && old.SSHAuth == "password" && old.PublicSSH != s.PublicSSH &&
			old.Fingerprint == "" && s.Fingerprint == "" && old.Address == s.Address && old.Port == s.Port && old.Account == s.Account {
			secret, err := c.unseal(old)
			if err != nil {
				return err
			}
			defer clear(secret)
			s.SealedPassword = c.vault.Seal(nil, nil, secret, s.binding())
			return nil
		}
		if old.PasswordPending || old.SSHAuth != "password" || !bytes.Equal(old.binding(), s.binding()) {
			return errors.New("Für den neuen Server oder das geänderte Dienstkonto das Passwort eingeben")
		}
		s.SealedPassword = old.SealedPassword
		return nil
	}
	if len(*input) > 4096 {
		return errors.New("Das SSH-Passwort darf höchstens 4096 Byte lang sein")
	}
	if err := c.initVault(true); err != nil {
		return err
	}
	secret := []byte(*input)
	defer clear(secret)
	s.SealedPassword = c.vault.Seal(nil, nil, secret, s.binding())
	return nil
}

func (c *Control) pin(s *managed, fp string) error {
	secret, err := c.unseal(*s)
	if err != nil {
		return err
	}
	defer clear(secret)
	s.Fingerprint = fp
	if err := s.validate(false); err != nil {
		return err
	}
	s.SealedPassword = c.vault.Seal(nil, nil, secret, s.binding())
	return nil
}

// PendingSSH returns no credentials. The caller contacts only an explicitly
// registered, inactive target. A concurrent edit invalidates the pin revision.
func (c *Control) PendingSSH(change ServerChange) (Target, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if change.Revision != c.current.Revision {
		return Target{}, ErrConflict
	}
	s := c.current.Servers[change.Server.Name]
	_, off := slices.BinarySearch(c.current.Disabled, s.Name)
	if change.Operation != "identify" || change.Password != nil || c.demo || !off || s.PasswordPending || s.SSHAuth != "password" || s.Fingerprint != "" {
		return Target{}, errors.New("Serveridentität kann nur für einen neuen, ausgeschalteten Linux-Passwortzugang abgerufen werden")
	}
	return Target{Address: s.Address, Port: s.Port, Public: s.PublicSSH}, nil
}

// PausePassword prevents automatic attempts with a rejected credential.
// A delayed failure must never turn off a subsequently edited registration.
func (c *Control) PausePassword(name string, revision int) error {
	return c.pauseRejected(name, revision, nil)
}

func (c *Control) PauseKey(t Target) error {
	return c.pauseRejected(t.Name, 0, &t)
}

func (c *Control) pauseRejected(name string, revision int, target *Target) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	next := c.current
	s := next.Servers[name]
	_, off := slices.BinarySearch(next.Disabled, name)
	if off || s.Method != "ssh" {
		return nil
	}
	if target == nil {
		if s.SSHAuth != "password" || s.LoginRevision != revision {
			return nil
		}
	} else if s.SSHAuth == "password" || target.Signer == nil || s.Generation != target.Generation ||
		s.Account != target.Account || s.Fingerprint != target.Fingerprint || !bytes.Equal(s.signer().PublicKey().Marshal(), target.Signer.PublicKey().Marshal()) {
		return nil
	}
	next.Disabled = append(slices.Clone(next.Disabled), name)
	next.Revision++
	return c.apply(next, true)
}
