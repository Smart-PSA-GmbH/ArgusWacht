// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package control

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func passwordChange(c *Control, r Registration, op string, password *string) error {
	_, err := c.Configure(ServerChange{Revision: c.View().Revision, Operation: op, Server: r, Password: password}, nil)
	return err
}

func TestPasswordLoginLifecycle(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	c := openServers(t, path, false)
	r := sshServer()
	fp := r.Fingerprint
	r.SSHAuth, r.Fingerprint = "password", ""
	pw := "  Test-only: überraschung / xyz  "
	if err := passwordChange(c, r, "create", &pw); err != nil {
		t.Fatal(err)
	}
	view := serverView(t, c, r.Name)
	if !view.PasswordSet || view.PublicKey != "" || view.Fingerprint != "" || c.Enabled(r.Name, "ssh") {
		t.Fatal("unexpected initial state")
	}
	secret, err := os.ReadFile(filepath.Join(dir, "ssh-password.key"))
	if err != nil || len(secret) != 32 {
		t.Fatal("missing local protection key", err)
	}
	for _, file := range []string{"settings.json", "ssh-password.key"} {
		info, err := os.Stat(filepath.Join(dir, file))
		if err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
			t.Fatal("bad permissions", err)
		}
	}
	raw, err := os.ReadFile(path)
	if err != nil || bytes.Contains(raw, []byte(pw)) || bytes.Contains(raw, secret) || bytes.Contains(raw, []byte("ssh_seed")) {
		t.Fatal("sensitive settings exposed", err)
	}
	if err := c.Update(Patch{Revision: c.View().Revision, Disabled: &[]string{}}); err == nil || len(c.Targets()) != 0 {
		t.Fatal("unconfirmed host was activated")
	}
	identify := ServerChange{Revision: c.View().Revision, Operation: "identify", Server: Registration{}}
	identify.Server.Name = r.Name
	identify.Server.Address = "10.99.99.99"
	if endpoint, err := c.PendingSSH(identify); err != nil || endpoint.Address != r.Address || endpoint.Port != r.Port || endpoint.Public {
		t.Fatal("identity retrieval did not use registered endpoint")
	}
	pin := Registration{}
	pin.Name, pin.Fingerprint = r.Name, "invalid"
	rejectChange(t, c, "pin", pin, nil)
	pin.Fingerprint = fp
	configure(t, c, "pin", pin, nil)
	if _, err := c.PendingSSH(identify); !errors.Is(err, ErrConflict) {
		t.Fatal("stale revision accepted")
	}
	identify.Revision = c.View().Revision
	if _, err := c.PendingSSH(identify); err == nil {
		t.Fatal("re-probed a confirmed target")
	}
	rejectChange(t, c, "pin", pin, nil)
	if c.Enabled(r.Name, "ssh") {
		t.Fatal("pin enabled a target")
	}
	disabledServers(t, c)
	c = openServers(t, path, false)
	target := c.Targets()[r.Name]
	if target.Password != pw || target.Signer != nil || target.Fingerprint != fp || target.LoginRevision < 1 {
		t.Fatal("lost credential or pin")
	}
	if strings.Contains(fmt.Sprintf("%+v %#v", target, target), pw) {
		t.Fatal("password exposed in diagnostic output")
	}
	public, err := json.Marshal([]any{c.Hosts(), c.Servers(), c.View(), target})
	if err != nil || bytes.Contains(public, []byte(pw)) || bytes.Contains(public, []byte("ssh_password_box")) {
		t.Fatal("credential leaked in public data")
	}
	// Edits with no secret must keep the original account, endpoint and pin.
	for _, field := range []string{"address", "port", "account", "fingerprint"} {
		other := r
		switch field {
		case "address":
			other.Address = "10.1.1.4"
		case "port":
			other.Port = 99
		case "account":
			other.Account = "changed"
		case "fingerprint":
			other.Fingerprint = "SHA256:BAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
		}
		rejectChange(t, c, "update", other, nil)
	}
	configure(t, c, "update", r, nil)
	disabledServers(t, c)
	if got := c.Targets()[r.Name]; got.Password != pw || got.Fingerprint != fp {
		t.Fatal("lost stored login on edit")
	}
	replacement := "synthetic-new"
	if err := passwordChange(c, r, "update", &replacement); err != nil {
		t.Fatal(err)
	}
	disabledServers(t, c)
	got := c.Targets()[r.Name]
	if got.Password != replacement || got.LoginRevision == target.LoginRevision {
		t.Fatal("credential rotation failed")
	}
	if err := c.PausePassword(r.Name, target.LoginRevision); err != nil || !c.Enabled(r.Name, "ssh") {
		t.Fatal("outdated worker disabled a new login")
	}
	if err := c.PausePassword(r.Name, got.LoginRevision); err != nil {
		t.Fatal(err)
	}
	c = openServers(t, path, false)
	if c.Enabled(r.Name, "ssh") || len(c.Targets()) != 0 {
		t.Fatal("failed login re-enabled on restart")
	}
	configure(t, c, "update", sshServer(), nil)
	if v := serverView(t, c, r.Name); v.PasswordSet || v.PublicKey == "" || len(c.current.Servers[r.Name].SealedPassword) != 0 {
		t.Fatal("switching to public key left a password")
	}
}

func TestPasswordValidationAndDemo(t *testing.T) {
	r := sshServer()
	pw := "test-only"
	c := openServers(t, "", false)
	for _, variant := range []string{"key", "windows", "root", "collector", "missing", "invalid", "oversized"} {
		x, secret := r, &pw
		x.SSHAuth = "password"
		switch variant {
		case "key":
			x.SSHAuth = ""
		case "windows":
			x.Platform = "windows"
			x.Account = `domain\reader`
		case "root":
			x.Account = "root"
		case "collector":
			x.Method = "collector"
			x.Account = ""
			x.Fingerprint = ""
			x.Address = ""
			x.Port = 0
		case "missing":
			secret = nil
		case "invalid":
			x.SSHAuth = "other"
		case "oversized":
			long := strings.Repeat("x", 4097)
			secret = &long
		}
		if err := passwordChange(c, x, "create", secret); err == nil || strings.Contains(err.Error(), pw) || c.View().Revision != 1 {
			t.Fatal(variant)
		}
	}
	demo := openServers(t, "", true)
	r.SSHAuth, r.Fingerprint = "password", ""
	configure(t, demo, "create", r, nil)
	if serverView(t, demo, r.Name).PasswordSet || len(demo.Targets()) > 0 || demo.vault != nil {
		t.Fatal("demo created a password credential")
	}
	if _, err := demo.PendingSSH(ServerChange{Revision: 2, Operation: "identify", Server: r}); err == nil {
		t.Fatal("demo allowed a connection")
	}
}

func TestMissingPasswordKeyFailsClosed(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	c := openServers(t, path, false)
	r := sshServer()
	r.SSHAuth = "password"
	secret := "synthetic"
	if err := passwordChange(c, r, "create", &secret); err != nil {
		t.Fatal(err)
	}
	key := filepath.Join(dir, "ssh-password.key")
	if err := os.Remove(key); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(path, hosts, "", false); !errors.Is(err, errPasswordKey) {
		t.Fatal("missing password key silently accepted")
	}
	if _, err := os.Stat(key); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("lost key overwritten")
	}
}
