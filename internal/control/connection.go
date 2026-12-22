// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package control

import (
	"errors"
	"slices"
	"time"
)

// Connection is the latest local observation, not a stored credential.
type Connection struct {
	State   string    `json:"state"`
	Message string    `json:"message"`
	Time    time.Time `json:"time"`
}

func (c *Control) target(s managed) (Target, error) {
	if c.demo || s.Method != "ssh" || s.Fingerprint == "" || s.PasswordPending {
		return Target{}, errors.New("Zuerst den SSH-Zugang einrichten und die Serveridentität bestätigen")
	}
	t := Target{Name: s.Name, Platform: s.Platform, Address: s.Address, Account: s.Account, Fingerprint: s.Fingerprint, Port: s.Port, LoginRevision: s.LoginRevision, Generation: s.Generation}
	t.Public = s.PublicSSH
	if s.SSHAuth == "password" {
		secret, err := c.unseal(s)
		if err != nil {
			return Target{}, err
		}
		t.Password = string(secret)
		clear(secret)
	} else {
		t.Signer = s.signer()
	}
	return t, nil
}

// BeginSSHTest selects only a saved, explicitly confirmed, inactive target.
// No credentials or target overrides are accepted from the test request.
func (c *Control) BeginSSHTest(change ServerChange) (Target, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if change.Revision != c.current.Revision {
		return Target{}, ErrConflict
	}
	s := c.current.Servers[change.Server.Name]
	_, off := slices.BinarySearch(c.current.Disabled, s.Name)
	if change.Operation != "test" || change.Password != nil || !off {
		return Target{}, errors.New("Der Einzeltest erfordert einen ausgeschalteten SSH-Zugang")
	}
	t, err := c.target(s)
	if err != nil {
		return Target{}, err
	}
	if prev := c.connections[s.Name]; prev.State == "testing" {
		return Target{}, errors.New("Ein Verbindungstest läuft bereits")
	}
	c.connections[s.Name] = Connection{"testing", "Anmeldung und Leserechte werden geprüft", time.Now().UTC()}
	return t, nil
}

// ReportSSH ignores late results from replaced targets and stopped workers.
func (c *Control) ReportSSH(t Target, check bool, state, message string) (Connection, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := c.current.Servers[t.Name]
	_, off := slices.BinarySearch(c.current.Disabled, t.Name)
	if s.Method != "ssh" || off != check || !check && !c.inventoryActive(t.Name) || s.Generation != t.Generation || s.LoginRevision != t.LoginRevision || s.Account != t.Account || s.Fingerprint != t.Fingerprint || check && c.connections[t.Name].State != "testing" {
		return Connection{}, ErrConflict
	}
	result := Connection{state, message, time.Now().UTC()}
	c.connections[t.Name] = result
	return result, nil
}
