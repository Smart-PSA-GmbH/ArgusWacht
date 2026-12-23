// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package control

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func watchService(c *Control, host, alias, unit string) error {
	change := ServerChange{Operation: "watch_service", Revision: c.View().Revision, WatchAlias: alias, WatchUnit: unit}
	change.Server.Name = host
	if unit == "" {
		change.Operation = "unwatch_service"
	}
	_, err := c.Configure(change, nil)
	return err
}

func TestWatchServiceSelection(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		if watchService(openServers(t, "", true), "win", "app", "EventLog") == nil {
			t.Fatal("demo sample accepted as a live inventory")
		}
		c := openServers(t, "", false)
		reject := func(alias, unit string) {
			t.Helper()
			rev := c.View().Revision
			if watchService(c, "win", alias, unit) == nil || c.View().Revision != rev {
				t.Fatal("invalid watch accepted", alias, unit)
			}
		}
		reject("app", "Local.App")
		report := func(names ...string) {
			t.Helper()
			if !c.ReportCollectorServices("win", []byte("static"), names, false) {
				t.Fatal("report failed")
			}
		}
		report("Local.App", "TermService")
		reject("app", "TermService")
		reject("app", "Missing")
		reject("app", "")
		// Network logons still provide a native inventory without RDP.
		disabledServers(t, c, "win/rdp", "win/interactive")
		for _, bad := range []string{"", "Admin", "user@name", "a.b", "a/b", "1app", strings.Repeat("x", 33)} {
			reject(bad, "Local.App")
		}
		time.Sleep(inventoryLifetime + time.Second)
		reject("app", "Local.App")
		report("Local.App")
		c.ReportCollectorServices("win", []byte("static"), nil, true)
		reject("app", "Local.App")
		report("Local.App")
		at := time.Now()
		time.Sleep(time.Second)
		if err := watchService(c, "win", "app_1", "Local.App"); err != nil {
			t.Fatal(err)
		}
		services := c.Availability()["win"].Services
		watch := services["unit.app_1"]
		if len(services) != 1 || !watch.Running || watch.Start == 0 || !watch.At.Equal(at) {
			t.Fatal("selected unit should be a baseline at inventory time", watch)
		}
		report("LOCAL.APP", "Other")
		reject("another", "LOCAL.APP")
		reject("app_1", "Other")
		if !c.Availability()["win"].Services["unit.app_1"].Running {
			t.Fatal("Windows service names are case insensitive")
		}
		report()
		if obs := c.Availability()["win"].Services["unit.app_1"]; obs.Running || obs.At.IsZero() {
			t.Fatal("missing unit did not produce an observation", obs)
		}
		disabledServers(t, c, "win")
		if err := watchService(c, "win", "app_1", ""); err != nil || len(serverView(t, c, "win").WatchedServices) != 0 {
			t.Fatal("cannot remove watch on an offline host", err)
		}
	})
}

func TestWatchServicePersistence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	c := openServers(t, path, false)
	const unit = "private@tenant-name.service"
	c.ReportCollectorServices("web", []byte("static"), []string{unit}, false)
	if err := watchService(c, "web", "portal", unit); err != nil {
		t.Fatal(err)
	}
	first := c.Availability()["web"].Services["unit.portal"]
	if b, err := json.Marshal(c.Availability()); err != nil || strings.Contains(string(b), "tenant-name") || !first.Running {
		t.Fatal("only the chosen alias may appear in observations", err)
	}
	c = openServers(t, path, false)
	serverView(t, c, "web").WatchedServices["portal"] = "tampered"
	if serverView(t, c, "web").WatchedServices["portal"] != unit || c.Availability()["web"].Services["unit.portal"].Start != first.Start {
		t.Fatal("watch was lost or mutable through the server view")
	}
	c.ReportCollectorServices("web", []byte("static"), []string{strings.ToUpper(unit)}, false)
	if obs := c.Availability()["web"].Services["unit.portal"]; obs.Running || obs.At.IsZero() {
		t.Fatal("Linux unit comparison must be exact", obs)
	}
}

func TestWatchServiceBuiltInPrecedence(t *testing.T) {
	c := openServers(t, "", false)
	r := sshServer()
	configure(t, c, "create", r, nil)
	disabledServers(t, c)
	target := sourceTarget(t, c, r.Name, "ssh.service", "nginx.service")
	if err := watchService(c, r.Name, "proxy", "nginx.service"); err != nil {
		t.Fatal(err)
	}
	initial := c.Availability()[r.Name].Services["unit.proxy"]
	if !initial.Running || c.Enabled(r.Name, "nginx") {
		t.Fatal("watch must work independently of log collection")
	}
	if err := sourceAction(c, r, "enable_source", "nginx"); err != nil {
		t.Fatal(err)
	}
	if _, ok := c.Availability()[r.Name].Services["unit.proxy"]; ok {
		t.Fatal("duplicate service monitoring")
	}
	disabledServers(t, c, r.Name+"/nginx")
	if resumed := c.Availability()[r.Name].Services["unit.proxy"]; resumed.Start <= initial.Start || !resumed.At.IsZero() {
		t.Fatal("stale observation on reactivation", resumed)
	}
	c.ReportSSHServices(target, []string{"nginx.service"}, false)
	if !c.Availability()[r.Name].Services["unit.proxy"].Running {
		t.Fatal("watch did not resume")
	}
	r.Address = "10.1.2.4"
	configure(t, c, "update", r, nil)
	if len(serverView(t, c, r.Name).WatchedServices) != 0 {
		t.Fatal("watch carried over to a replacement host")
	}
}
