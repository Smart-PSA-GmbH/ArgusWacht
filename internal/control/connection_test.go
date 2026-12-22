// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package control

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestPendingPasswordSetup(t *testing.T) {
	r := sshServer()
	fp := r.Fingerprint
	r.SSHAuth, r.Fingerprint = "password", ""
	path := filepath.Join(t.TempDir(), "settings.json")
	draft := managed{Registration: r, PasswordPending: true, Generation: 1}
	initial := settings{Servers: map[string]managed{r.Name: draft}, Disabled: []string{r.Name}, Revision: 1, Cooldown: 300}
	if err := save(path, initial); err != nil {
		t.Fatal(err)
	}
	c := openServers(t, path, false)
	if len(c.Targets()) != 0 || serverView(t, c, r.Name).PasswordSet {
		t.Fatal("draft has live credentials")
	}
	change := ServerChange{Operation: "identify", Revision: 1, Server: r}
	if _, err := c.PendingSSH(change); err == nil {
		t.Fatal("reached an unconfigured target")
	}
	change.Operation = "test"
	if _, err := c.BeginSSHTest(change); err == nil {
		t.Fatal("draft test allowed")
	}
	rejectChange(t, c, "update", r, nil)
	rejectChange(t, c, "pin", sshServer(), nil)
	if err := c.Update(Patch{Revision: 1, Disabled: &[]string{}}); err == nil {
		t.Fatal("draft could be enabled")
	}
	secret := "synthetic credential"
	if err := passwordChange(c, r, "update", &secret); err != nil {
		t.Fatal(err)
	}
	change.Revision = c.View().Revision
	if _, err := c.BeginSSHTest(change); err == nil {
		t.Fatal("test before host key confirmation")
	}
	r.Fingerprint = fp
	configure(t, c, "pin", r, nil)
	c = openServers(t, path, false)
	if v := serverView(t, c, r.Name); !v.PasswordSet || v.Fingerprint != fp {
		t.Fatal("setup failed")
	}
	if _, err := c.BeginSSHTest(change); !errors.Is(err, ErrConflict) {
		t.Fatal("stale revision accepted")
	}
	change.Revision = c.View().Revision
	change.Server.Address = "10.99.99.99"
	target, err := c.BeginSSHTest(change)
	if err != nil || target.Address != r.Address || target.Password != secret {
		t.Fatal("did not use the saved credentials")
	}
	if _, err := c.BeginSSHTest(change); err == nil {
		t.Fatal("overlapping connection tests")
	}
	if err := c.Update(Patch{Revision: change.Revision, Disabled: &[]string{}}); err == nil || len(c.Targets()) != 0 {
		t.Fatal("monitoring started during a connection test")
	}
	result, err := c.ReportSSH(target, true, "tested", "ok")
	if err != nil || result.Time.IsZero() || serverView(t, c, r.Name).Connection.State != "tested" || len(c.Targets()) != 0 {
		t.Fatal("a check must not activate monitoring")
	}
	disabledServers(t, c)
	change.Revision = c.View().Revision
	if _, err := c.BeginSSHTest(change); err == nil {
		t.Fatal("test allowed on a running target")
	}
	if _, err := c.ReportSSH(target, false, "online", "ok"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ReportSSH(target, false, "error", "login"); err != nil {
		t.Fatal(err)
	}
	if err := c.PausePassword(r.Name, target.LoginRevision); err != nil {
		t.Fatal(err)
	}
	if v := serverView(t, c, r.Name); v.Connection == nil || v.Connection.State != "error" || c.Enabled(r.Name, "ssh") {
		t.Fatal("authentication failure hidden after pause")
	}
	configure(t, c, "update", r, nil)
	if _, err := c.ReportSSH(target, false, "online", "late"); !errors.Is(err, ErrConflict) || serverView(t, c, r.Name).Connection != nil {
		t.Fatal("old result carried to edited registration")
	}
}

func TestNoTestingInDemo(t *testing.T) {
	c := openServers(t, "", true)
	r := sshServer()
	configure(t, c, "create", r, nil)
	if _, err := c.BeginSSHTest(ServerChange{Operation: "test", Revision: c.View().Revision, Server: r}); err == nil {
		t.Fatal("test allowed in demo")
	}
}
