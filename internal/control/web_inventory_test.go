// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package control

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"feuerwache.local/monitor/internal/policy"
)

func TestDockerWebHints(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, err := Open("", policy.Hosts{"box": {Name: "box", Platform: "linux", Collectors: []string{"docker"}}}, "", false)
		if err != nil {
			t.Fatal(err)
		}
		at := time.Now()
		for _, name := range []string{"nginx-backup", "notnginx", "app-nothttpd-1", "myapache", "apache-dev"} {
			c.ObserveDocker("box", name, "start", at)
		}
		c.ObserveDocker("box", "nginx", "create", at)
		c.ObserveDocker("box", "nginx", "start", at.Add(-dockerHintLifetime-time.Second))
		c.ObserveDocker("box", "nginx", "start", at.Add(time.Hour))
		if serverView(t, c, "box").RunningServices != nil {
			t.Fatal("false signal")
		}
		c.ObserveDocker("box", "tenant-nginx-1", "start", at)
		c.ObserveDocker("box", "tenant-nginx-2", "restart", at)
		c.ObserveDocker("box", "tenant_httpd_1", "unpause", at)
		c.ObserveDocker("box", "tenant-nginx-1", "stop", at)
		if len(c.Availability()["box"].Services) != 0 {
			t.Fatal("docker hints affected availability monitoring")
		}
		view := serverView(t, c, "box")
		v := view.RunningServices
		if v == nil || v.State != "docker" || len(v.Names) != 0 || !slices.Equal(v.Docker, []string{"apache", "nginx"}) ||
			c.Enabled("box", "nginx") || c.Enabled("box", "apache") {
			t.Fatal("hints must be separate from native services and monitoring switches", v)
		}
		if b, err := json.Marshal(view); err != nil || strings.Contains(string(b), "tenant") {
			t.Fatal("unexpected container name in service view", err)
		}
		c.ObserveDocker("box", "tenant-nginx-2", "die", at)
		c.ObserveDocker("box", "tenant-nginx-2", "start", at.Add(-time.Millisecond))
		if !slices.Equal(serverView(t, c, "box").RunningServices.Docker, []string{"apache"}) {
			t.Fatal("stale edge resurrected container")
		}
		time.Sleep(dockerHintLifetime + time.Second)
		synctest.Wait()
		if serverView(t, c, "box").RunningServices != nil || len(c.web.docker) != 0 {
			t.Fatal("stale hints")
		}
		c.ObserveDocker("box", "nginx", "start", time.Now())
		disabledServers(t, c, "box/docker")
		c.ObserveDocker("box", "apache", "start", time.Now())
		disabledServers(t, c)
		if serverView(t, c, "box").RunningServices != nil {
			t.Fatal("hints survived disabled source")
		}
	})
}
