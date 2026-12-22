// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package control

import (
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestExternalScopeAndInventory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	c := openServers(t, path, false)
	r := sshServer()
	fp := r.Fingerprint
	r.Address, r.SSHAuth, r.Fingerprint = "gateway.example.org", "password", ""
	secret := "synthetic credential"
	if err := passwordChange(c, r, "create", &secret); err != nil {
		t.Fatal(err)
	}
	r.PublicSSH = true
	query := ServerChange{Operation: "identify", Revision: c.View().Revision, Server: r}
	if ep, err := c.PendingSSH(query); err != nil || ep.Public || ep.Password != "" {
		t.Fatal("request must not override private target")
	}
	configure(t, c, "update", r, nil)
	query.Revision = c.View().Revision
	if ep, err := c.PendingSSH(query); err != nil || !ep.Public || ep.Password != "" || ep.Address != r.Address {
		t.Fatal("wrong public target")
	}
	if err := c.Update(Patch{Revision: c.View().Revision, Disabled: &[]string{}}); err == nil {
		t.Fatal("missing host key accepted")
	}
	r.Fingerprint = fp
	configure(t, c, "pin", r, nil)
	disabledServers(t, c)
	c = openServers(t, path, false)
	target := c.Targets()[r.Name]
	if !target.Public || target.Password != secret || target.Fingerprint != fp {
		t.Fatal("public target lost on restart")
	}
	names := []string{"mosquitto.service", "ssh.service"}
	if !c.ReportSSHServices(target, names, false) {
		t.Fatal("inventory rejected")
	}
	v := serverView(t, c, r.Name)
	if !slices.Equal(v.RunningServices.Names, names) || len(v.Services) != 1 || v.Services[0] != "ssh" {
		t.Fatal("discovery changed active log sources")
	}
	v.RunningServices.Names[0] = "tampered"
	saved := c.running[r.Name]
	saved.Time = time.Now().Add(-3 * time.Minute)
	c.running[r.Name] = saved
	if serverView(t, c, r.Name).RunningServices.State != "stale" {
		t.Fatal("unmarked old report")
	}
	c.ReportSSHServices(target, nil, true)
	if v := serverView(t, c, r.Name).RunningServices; v.State != "error" || !slices.Equal(names, v.Names) {
		t.Fatal("lost last valid names")
	}
	disabledServers(t, c, r.Name+"/ssh")
	if c.ReportSSHServices(target, names, false) || serverView(t, c, r.Name).RunningServices != nil {
		t.Fatal("disabled target")
	}
	r.PublicSSH = false
	r.Fingerprint = ""
	rejectChange(t, c, "update", r, nil)
}

func TestPublicValidation(t *testing.T) {
	r := sshServer()
	r.PublicSSH = true
	for _, addr := range []string{"server.example.org", "8.8.8.8", "2606:4700:4700::1111"} {
		r.Address = addr
		if err := r.validate(false); err != nil {
			t.Fatal(err)
		}
	}
	for _, addr := range []string{"localhost", "127.0.0.1", "169.254.169.254", "10.0.0.2", "::1", "fc00::1", "https://server.example.org"} {
		r.Address = addr
		if r.validate(false) == nil {
			t.Fatal("invalid public target", addr)
		}
	}
}
