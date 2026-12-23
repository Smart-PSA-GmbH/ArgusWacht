// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package control

import (
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"feuerwache.local/monitor/internal/policy"
)

func TestAvailabilityUsesFreshSystemInventory(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := policy.Host{Name: "edge", Platform: "linux", Collectors: []string{"native", "nginx", "apache", "keycloak", "mqtt", "kubernetes", "fail2ban", "docker", "json"}, Applications: []string{"portal"}}
		c, err := Open("", policy.Hosts{h.Name: h}, "", false)
		if err != nil {
			t.Fatal(err)
		}
		view := func() policy.Availability { return c.Availability()[h.Name] }
		initial := view()
		if initial.Start == 0 || initial.Start != c.AvailabilityStart(h.Name) || len(initial.Services) != 8 || !initial.Services["ssh"].At.IsZero() {
			t.Fatal("expected system services only, without an initial result", initial)
		}
		report := func(names []string, failed bool) {
			t.Helper()
			if !c.ReportCollectorServices(h.Name, []byte("static"), names, failed) {
				t.Fatal("inventory rejected")
			}
		}
		report([]string{"sshd@01.service", "nginx.service", "httpd.service", "keycloak.service", "mosquitto.service", "k3s-agent.service", "fail2ban.service", "snap.docker.dockerd.service"}, false)
		for _, code := range []string{"ssh", "nginx", "apache", "keycloak", "mqtt", "kubernetes", "fail2ban", "docker"} {
			if obs := view().Services[code]; !obs.Running || obs.Start == 0 || !obs.At.Equal(time.Now()) {
				t.Errorf("missing active %s: %+v", code, obs)
			}
		}
		report(nil, true)
		if !view().Services["nginx"].At.IsZero() {
			t.Fatal("failed inventory interpreted as evidence")
		}
		c.ObserveDocker(h.Name, "tenant-nginx-1", "start", time.Now())
		report(nil, false)
		if obs := view().Services["nginx"]; obs.Running || obs.At.IsZero() {
			t.Fatal("Docker hint overrode a successful empty inventory", obs)
		}
		time.Sleep(inventoryLifetime + time.Second)
		if !view().Services["nginx"].At.IsZero() {
			t.Fatal("stale inventory used")
		}
		disabledServers(t, c, h.Name+"/ssh")
		if view().Start != initial.Start || len(view().Services) != 0 || c.ReportCollectorServices(h.Name, []byte("static"), nil, false) {
			t.Fatal("collector without native input must retain host checks only")
		}
	})
}

func TestAvailabilityWindowsCollector(t *testing.T) {
	c := openServers(t, "", false)
	r := windowsCollector()
	configure(t, c, "create", r, nil)
	configure(t, c, "enroll", r, serverCA(t))
	if c.AvailabilityStart(r.Name) != 0 {
		t.Fatal("inactive host monitored")
	}
	disabledServers(t, c)
	der := c.Certificates()[0]
	h, ok := c.Collector(r.Name, der)
	if !ok || h.Instance == 0 || c.Availability()[r.Name].Instance != h.Instance {
		t.Fatal("collector generation missing")
	}
	if !c.ReportCollectorServices(r.Name, der, []string{"TermService", "IPBan"}, false) || c.ReportCollectorServices(r.Name, []byte("other"), nil, false) {
		t.Fatal("collector authentication")
	}
	services := c.Availability()[r.Name].Services
	if len(services) != 2 || !services["rdp"].Running || !services["ipban"].Running {
		t.Fatal("expected RDP and IPBan only", services)
	}
	disabledServers(t, c, "web/ssh")
	if c.AvailabilityStart("web") == 0 {
		t.Fatal("host with active JSON application missing")
	}
	disabledServers(t, c, "web/ssh", "web/portal")
	if _, ok := c.Availability()["web"]; ok || c.AvailabilityStart("web") != 0 {
		t.Fatal("host with all sources inactive monitored")
	}
}

func TestAvailabilityRevisions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := save(path, settings{Revision: 42, Cooldown: 300}); err != nil {
		t.Fatal(err)
	}
	c := openServers(t, path, false)
	if c.AvailabilityStart("web") != 42 {
		t.Fatal("legacy settings not upgraded")
	}
	r := sshServer()
	configure(t, c, "create", r, nil)
	disabledServers(t, c)
	target := sourceTarget(t, c, r.Name, "ssh.service", "nginx.service")
	if err := sourceAction(c, r, "enable_source", "nginx"); err != nil {
		t.Fatal(err)
	}
	view := func() policy.Availability { return c.Availability()[r.Name] }
	initial := view()
	if initial.Instance != target.Generation || initial.Start == 0 || !initial.Services["ssh"].Running || initial.Services["nginx"].Start == 0 || !initial.Services["nginx"].At.IsZero() {
		t.Fatal("activation reused an earlier inventory", initial)
	}
	c.ReportSSHServices(target, []string{"ssh.service", "nginx.service"}, false)
	disabledServers(t, c, r.Name+"/nginx")
	if _, ok := view().Services["nginx"]; ok {
		t.Fatal("disabled service monitored")
	}
	disabledServers(t, c)
	again := view()
	if again.Start != initial.Start || !again.Services["ssh"].Running || again.Services["nginx"].Start <= initial.Services["nginx"].Start || !again.Services["nginx"].At.IsZero() {
		t.Fatal("quick source toggle must reset only that service", again)
	}
	c = openServers(t, path, false)
	if v := view(); v.Start != again.Start || v.Services["nginx"].Start != again.Services["nginx"].Start || !v.Services["ssh"].At.IsZero() || c.AvailabilityStart("web") != 42 {
		t.Fatal("restart changed activation or persisted a sample", v)
	}
	disabledServers(t, c, r.Name)
	disabledServers(t, c)
	if view().Start <= again.Start || view().Services["ssh"].Start <= again.Services["ssh"].Start {
		t.Fatal("quick host toggle reused an old activation")
	}
	r.Address = "10.1.2.4"
	configure(t, c, "update", r, nil)
	disabledServers(t, c)
	if view().Instance == target.Generation || c.ReportSSHServices(target, nil, false) {
		t.Fatal("replacement accepted old identity")
	}
}
