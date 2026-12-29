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

func TestDockerBrokerReplicas(t *testing.T) {
	c, err := Open("", policy.Hosts{"box": {Name: "box", Platform: "linux", Collectors: []string{"docker"}}}, "", false)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for _, name := range []string{"site-mqtt-client-1", "mqtt-exporter", "mqttbridge", "mqtt-broker-dev", "site-mosquitto-backup-1", "notmqtt-2"} {
		c.ObserveDocker("box", name, "start", now)
	}
	const first = "site-staging-mqtt-broker-1"
	c.ObserveDocker("box", first, "create", now)
	if serverView(t, c, "box").RunningServices != nil {
		t.Fatal("unrelated names or create event treated as running broker")
	}
	for _, name := range []string{first, "tenant_mosquitto_2", "mqtt", "eclipse-mosquitto", "emqx", "vernemq", "hivemq"} {
		c.ObserveDocker("box", name, "start", now)
		v := serverView(t, c, "box")
		if v.RunningServices == nil || !slices.Equal(v.RunningServices.Docker, []string{"mqtt"}) || c.Enabled("box", "mqtt") {
			t.Fatalf("wrong broker hint for %q: %+v", name, v.RunningServices)
		}
		c.ObserveDocker("box", name, "die", now)
	}
	c.ObserveDocker("box", first, "start", now)
	c.ObserveDocker("box", "site_staging_mqtt_broker_2", "restart", now)
	c.ObserveDocker("box", first, "pause", now)
	v := serverView(t, c, "box")
	if v.RunningServices == nil || !slices.Equal(v.RunningServices.Docker, []string{"mqtt"}) {
		t.Fatal("second replica lost")
	}
	if data, err := json.Marshal(v); err != nil || strings.Contains(string(data), "staging") {
		t.Fatal("container name leaked")
	}
	c.ObserveDocker("box", "site_staging_mqtt_broker_2", "stop", now)
	if serverView(t, c, "box").RunningServices != nil {
		t.Fatal("stopped brokers still offered")
	}
}

func TestSSHDockerBrokerReader(t *testing.T) {
	c := openServers(t, "", false)
	r := sshServer()
	configure(t, c, "create", r, nil)
	disabledServers(t, c)
	target := sourceTarget(t, c, r.Name, "docker.service")
	if err := sourceAction(c, r, "enable_source", "docker"); err != nil {
		t.Fatal(err)
	}
	in := sourceInput(t, c, target, "docker")
	old := in
	old.Start++
	if c.ReportSSHDockerMQTT(target, old, true) || c.ReportSSHDockerMQTT(target, sourceInput(t, c, target, "native"), true) {
		t.Fatal("accepted stale or wrong source")
	}
	if !c.ReportSSHDockerMQTT(target, in, true) || c.Enabled(r.Name, "mqtt") || len(c.SSHInputs(target)) != 2 {
		t.Fatal("broker detection must only offer an optional reader")
	}
	if err := sourceAction(c, r, "probe_source", "mqtt"); err != nil {
		t.Fatal(err)
	}
	probe := sourceInput(t, c, target, "mqtt")
	if probe.Probe.IsZero() || !c.ReportInput(target, probe, "ready", "ok") || c.Enabled(r.Name, "mqtt") {
		t.Fatal("unexpected MQTT probe state")
	}
	if err := sourceAction(c, r, "enable_source", "mqtt"); err != nil {
		t.Fatal(err)
	}
	real := sourceInput(t, c, target, "mqtt")
	c.ObserveDocker(r.Name, "site-mqtt-broker-1", "start", time.Now())
	if !real.Probe.IsZero() || real.Start == 0 || !c.Reading(target, real) || !c.ReportSSHDockerMQTT(target, in, false) {
		t.Fatal("explicit activation did not start the MQTT reader")
	}
	v := serverView(t, c, r.Name)
	if len(v.RunningServices.Docker) != 0 || !c.Enabled(r.Name, "mqtt") || len(v.DetectedSources) != 1 {
		t.Fatal("inventory changes affected configured reader or native inventory")
	}
	disabledServers(t, c, r.Name+"/docker")
	if c.ReportSSHDockerMQTT(target, in, true) || !c.Reading(target, real) {
		t.Fatal("disabled Docker reader published a late hint or stopped MQTT")
	}
}

func TestDockerBrokerSnapshotLifetime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := openServers(t, "", false)
		der := clientLeaf(t, "gateway")
		if err := c.AcceptCollector(c.View().Revision, "gateway", "linux", []string{"docker"}, der); err != nil {
			t.Fatal(err)
		}
		disabledServers(t, c)
		if c.ReportCollectorDockerMQTT("gateway", []byte("old")) || !c.ReportCollectorDockerMQTT("gateway", der) {
			t.Fatal("collector identity mismatch")
		}
		v := serverView(t, c, "gateway")
		if v.RunningServices == nil || !slices.Equal(v.RunningServices.Docker, []string{"mqtt"}) || len(c.Availability()["gateway"].Services) > 0 {
			t.Fatal("unprivileged snapshot must not affect system services")
		}
		time.Sleep(inventoryLifetime)
		if serverView(t, c, "gateway").RunningServices != nil || sourceAction(c, v.Registration, "enable_source", "mqtt") == nil {
			t.Fatal("stale broker snapshot accepted")
		}
		c.ReportCollectorDockerMQTT("gateway", der)
		disabledServers(t, c, "gateway/docker")
		disabledServers(t, c)
		if serverView(t, c, "gateway").RunningServices != nil {
			t.Fatal("snapshot survived deactivation")
		}
	})
}

func TestDockerBrokerOfferedToPairedCollectors(t *testing.T) {
	for _, platform := range []string{"linux", "windows"} {
		t.Run(platform, func(t *testing.T) {
			c := openServers(t, "", false)
			const name = "edge"
			if err := c.AcceptCollector(c.View().Revision, name, platform, []string{"docker"}, clientLeaf(t, name)); err != nil {
				t.Fatal(err)
			}
			disabledServers(t, c)
			r := serverView(t, c, name).Registration
			c.ObserveDocker(name, "portal-staging-mqtt-broker-1", "start", time.Now())
			if c.Enabled(name, "mqtt") || sourceAction(c, r, "enable_source", "keycloak") == nil {
				t.Fatal("Docker hint enabled an unrelated or unrequested source")
			}
			if err := sourceAction(c, r, "enable_source", "mqtt"); err != nil || !c.Enabled(name, "mqtt") {
				t.Fatal("broker reader unavailable without native service", err)
			}
		})
	}
}
