// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package control

import (
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestRenameActiveCollector(t *testing.T) {
	const id, label = "client-123", "Gerätehaus Süd (Keller_1)"
	path := filepath.Join(t.TempDir(), "settings.json")
	c := openServers(t, path, false)
	der := clientLeaf(t, id)
	if err := c.AcceptCollector(c.View().Revision, id, "linux", []string{"native", "docker", "nginx"}, der); err != nil {
		t.Fatal(err)
	}
	if !c.PreviewCollectorServices(id, der, []string{"ssh.service"}, false) {
		t.Fatal("no preview")
	}
	if err := c.RenameServer(c.View().Revision, id, "Keller"); err != nil {
		t.Fatal(err)
	}
	if v := serverView(t, c, id); c.Enabled(id, "") || v.RunningServices == nil || v.RunningServices.State != "preview" {
		t.Fatal("rename altered paused client or preview")
	}
	disabledServers(t, c, id+"/docker")
	if !c.ReportCollectorServices(id, der, []string{"cron.service", "ssh.service"}, false) {
		t.Fatal("no live inventory")
	}
	if err := watchService(c, id, "cron", "cron.service"); err != nil {
		t.Fatal(err)
	}
	oldHost, _ := c.Host(id)
	web, availability, before := c.WebStart(id, "nginx"), c.Availability(), c.View()
	view := serverView(t, c, id)
	changes := c.Changes()
	if err := c.RenameServer(before.Revision, id, "  "+label+" "); err != nil {
		t.Fatal(err)
	}
	before.Revision++
	view.DisplayName = label
	if !reflect.DeepEqual(before, c.View()) || !reflect.DeepEqual(view, serverView(t, c, id)) || c.Changes() == changes {
		t.Fatal("rename must only change the public label and configuration revision")
	}
	if web == 0 || web != c.WebStart(id, "nginx") || !reflect.DeepEqual(availability, c.Availability()) {
		t.Fatal("rename lost the active monitoring baseline")
	}
	if _, exists := c.Host(label); exists {
		t.Fatal("display name became a policy ID")
	}
	reloaded := openServers(t, path, false)
	if host, ok := reloaded.Collector(id, der); !ok || !reflect.DeepEqual(host, oldHost) || !reloaded.Enabled(id, "ssh") || reloaded.Enabled(id, "docker") {
		t.Fatal("rename changed identity or source switches across restart")
	}
	if serverView(t, reloaded, id).DisplayName != label {
		t.Fatal("display name lost on restart")
	}
	if err := reloaded.PairCollector(reloaded.View().Revision, id, clientLeaf(t, id)); err != nil || serverView(t, reloaded, id).DisplayName != label {
		t.Fatal("certificate replacement lost the label", err)
	}
	if err := reloaded.RenameServer(reloaded.View().Revision, id, ""); err != nil {
		t.Fatal(err)
	}
	if v := serverView(t, openServers(t, path, false), id); v.DisplayName != "" || v.Name != id {
		t.Fatal("could not restore ID display")
	}
}

func TestRenameSSHServer(t *testing.T) {
	c := openServers(t, "", false)
	r := sshServer()
	r.SSHAuth = "password"
	pw := "fixture-password"
	if err := passwordChange(c, r, "create", &pw); err != nil {
		t.Fatal(err)
	}
	disabledServers(t, c)
	target := sourceTarget(t, c, r.Name, "ssh.service")
	if err := c.RenameServer(c.View().Revision, r.Name, "Gateway"); err != nil {
		t.Fatal(err)
	}
	v := serverView(t, c, r.Name)
	if v.Connection == nil || v.Connection.State != "online" || v.RunningServices == nil || !reflect.DeepEqual(c.Targets()[r.Name], target) {
		t.Fatal("rename interrupted the SSH connection or changed credentials")
	}
	configure(t, c, "update", r, nil)
	if serverView(t, c, r.Name).DisplayName != "Gateway" {
		t.Fatal("update lost display name")
	}
	configure(t, c, "remove", r, nil)
	configure(t, c, "create", sshServer(), nil)
	if serverView(t, c, r.Name).DisplayName != "" {
		t.Fatal("display name reused after removal")
	}
}

func TestRenameServerGuards(t *testing.T) {
	c := openServers(t, "", false)
	a, b := sshServer(), windowsCollector()
	configure(t, c, "create", a, nil)
	configure(t, c, "create", b, nil)
	if err := c.RenameServer(c.View().Revision, a.Name, "Keller"); err != nil {
		t.Fatal(err)
	}
	if !c.ServerIDInUse("win") || !c.ServerIDInUse("keller") || !c.ServerIDInUse(a.Name) || c.ServerIDInUse("neu") {
		t.Fatal("pairing conflict pre-check differs from registration")
	}
	rev, changed := c.View().Revision, c.Changes()
	if err := c.RenameServer(rev-1, a.Name, "Neu"); !errors.Is(err, ErrConflict) {
		t.Fatal("stale revision accepted")
	}
	for _, id := range []string{"win", "unknown"} {
		if c.RenameServer(rev, id, "Neu") == nil {
			t.Fatal("non-managed host accepted")
		}
	}
	for _, invalid := range []string{"WIN", "Linux-1", "kELLER", "\nKeller", "Server\t2", "<img>", "..", "----", "a\u202eb", strings.Repeat("ü", 65)} {
		if c.RenameServer(rev, b.Name, invalid) == nil {
			t.Fatalf("invalid display name %q accepted", invalid)
		}
	}
	r := sshServer()
	r.Name = "keller"
	rejectChange(t, c, "create", r, nil)
	if err := c.AcceptCollector(rev, "keller", "linux", nil, clientLeaf(t, "keller")); err == nil {
		t.Fatal("new collector shadowed another server's display name")
	}
	c.path = t.TempDir()
	if c.RenameServer(rev, b.Name, "Valid") == nil || c.View().Revision != rev || c.Changes() != changed || serverView(t, c, b.Name).DisplayName != "" {
		t.Fatal("rejected rename changed state")
	}
	c.path = ""
	if err := c.RenameServer(rev, b.Name, strings.Repeat("ü", 64)); err != nil {
		t.Fatal(err)
	}
}
