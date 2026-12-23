// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package control

import (
	"bytes"
	"errors"
	"maps"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func sourceAction(c *Control, r Registration, op, kind string) error {
	_, err := c.Configure(ServerChange{Revision: c.View().Revision, Server: r, Operation: op, Source: kind}, nil)
	return err
}

func sourceTarget(t *testing.T, c *Control, name string, units ...string) Target {
	t.Helper()
	target, ok := c.Targets()[name]
	if !ok {
		t.Fatal("no active SSH target")
	}
	if _, err := c.ReportSSH(target, false, "online", "ok"); err != nil || !c.ReportSSHServices(target, units, false) {
		t.Fatal("failed to report SSH inventory", err)
	}
	return target
}

func sourceInput(t *testing.T, c *Control, target Target, kind string) SSHInput {
	t.Helper()
	for _, in := range c.SSHInputs(target) {
		if in.Kind == kind {
			return in
		}
	}
	t.Fatalf("no input for %s", kind)
	return SSHInput{}
}

func TestDetectedSourceOptIn(t *testing.T) {
	c := openServers(t, "", false)
	r := sshServer()
	configure(t, c, "create", r, nil)
	disabledServers(t, c)
	target := c.Targets()[r.Name]
	units := []string{"containerd.service", "docker.service", "sshd@01.service", "ipban.service", "other-docker.service"}
	if !c.ReportSSHServices(target, units, false) {
		t.Fatal("inventory rejected")
	}
	if err := sourceAction(c, r, "enable_source", "docker"); err == nil {
		t.Fatal("accepted source before SSH connection confirmation")
	}
	target = sourceTarget(t, c, r.Name, units...)
	v := serverView(t, c, r.Name)
	want := map[string]string{"docker.service": "docker", "sshd@01.service": "ssh"}
	if !maps.Equal(v.DetectedSources, want) || c.Enabled(r.Name, "docker") || !slices.Equal(v.Collectors, []string{"native"}) {
		t.Fatal("incorrect source mapping or implicit activation")
	}
	direct := r
	direct.Collectors = []string{"native", "docker"}
	rejectChange(t, c, "update", direct, nil)
	rev := c.View().Revision
	for _, op := range []string{"enable_source", "probe_source"} {
		for _, kind := range []string{"", "native", "ssh", "ipban", "containerd", "mqtt", "docker.service", "../docker"} {
			if sourceAction(c, r, op, kind) == nil {
				t.Errorf("accepted %q for %s", kind, op)
			}
		}
	}
	_, err := c.Configure(ServerChange{Server: r, Operation: "enable_source", Source: "docker", Revision: rev - 1}, nil)
	if !errors.Is(err, ErrConflict) || c.View().Revision != rev {
		t.Fatal("accepted stale revision or mutated settings")
	}
	last := c.running[r.Name]
	last.Time = time.Now().Add(-3 * time.Minute)
	c.running[r.Name] = last
	if sourceAction(c, r, "enable_source", "docker") == nil || sourceAction(c, r, "probe_source", "docker") == nil {
		t.Fatal("accepted stale inventory")
	}
	c.ReportSSHServices(target, nil, true)
	if sourceAction(c, r, "enable_source", "docker") == nil || len(c.SSHInputs(target)) != 1 {
		t.Fatal("activated source from failed inventory")
	}
}

func TestWebReadersWithoutSystemService(t *testing.T) {
	units := []string{"nginx.service", "apache2.service", "httpd@portal.service", "not-nginx.service", "httpd-backup.service"}
	want := map[string]string{"nginx.service": "nginx", "apache2.service": "apache", "httpd@portal.service": "apache"}
	if !maps.Equal(detectedSources("linux", units), want) {
		t.Fatal("web service match must be exact")
	}
	path := filepath.Join(t.TempDir(), "settings.json")
	c := openServers(t, path, false)
	for _, r := range []Registration{sshServer(), windowsCollector()} {
		configure(t, c, "create", r, nil)
		if r.Method == "collector" {
			configure(t, c, "enroll", r, serverCA(t))
		}
		if sourceAction(c, r, "enable_source", "nginx") == nil {
			t.Fatal("activated a reader on a disabled host")
		}
		disabledServers(t, c)
		if r.Method == "ssh" {
			target := sourceTarget(t, c, r.Name, "docker.service")
			if err := sourceAction(c, r, "probe_source", "nginx"); err != nil {
				t.Fatal(err)
			}
			probe := sourceInput(t, c, target, "nginx")
			if c.WebStart(r.Name, "nginx") != 0 || !c.ReportInput(target, probe, "ready", "ok") {
				t.Fatal("probe created an activation or could not read both logs")
			}
		}
		if sourceAction(c, r, "enable_source", "httpd") == nil {
			t.Fatal("accepted a service alias as a reader")
		}
		if err := sourceAction(c, r, "enable_source", "nginx"); err != nil {
			t.Fatal(err)
		}
		start := c.WebStart(r.Name, "nginx")
		if start == 0 || c.WebStart(r.Name, "apache") != 0 {
			t.Fatal("incorrect opt-in")
		}
		if err := sourceAction(c, r, "enable_source", "apache"); err != nil {
			t.Fatal(err)
		}
		c = openServers(t, path, false)
		apache := c.WebStart(r.Name, "apache")
		if c.WebStart(r.Name, "nginx") != start || apache <= start {
			t.Fatal("restart or unrelated update lost the reader generation")
		}
		disabledServers(t, c, r.Name+"/nginx")
		if c.WebStart(r.Name, "nginx") != 0 || c.WebStart(r.Name, "apache") != apache {
			t.Fatal("pause did not isolate the selected web server")
		}
		disabledServers(t, c)
		if c.WebStart(r.Name, "nginx") <= start || c.WebStart(r.Name, "apache") != apache {
			t.Fatal("reactivation could read logs collected during a pause")
		}
	}
}

func TestSourceProbeIsReadOnly(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	c := openServers(t, path, false)
	r := sshServer()
	configure(t, c, "create", r, nil)
	disabledServers(t, c)
	target := sourceTarget(t, c, r.Name, "docker.service")
	rev := c.View().Revision
	for _, state := range []string{"error", "ready"} {
		if err := sourceAction(c, r, "probe_source", "docker"); err != nil {
			t.Fatal(err)
		}
		in := sourceInput(t, c, target, "docker")
		if in.Probe.IsZero() || c.Reading(target, in) || c.Enabled(r.Name, "docker") || sourceAction(c, r, "probe_source", "docker") == nil {
			t.Fatal("probe authorized event ingestion or a concurrent duplicate")
		}
		if serverView(t, c, r.Name).SourceStatus["docker"].State != "checking" || !c.ReportInput(target, in, state, "probe") {
			t.Fatal("missing probe status")
		}
		v := serverView(t, c, r.Name)
		if v.SourceStatus["docker"].State != state || c.ReportInput(target, in, "error", "late") || len(c.SSHInputs(target)) != 1 {
			t.Fatal("probe remained active or accepted a delayed result")
		}
		if c.View().Revision != rev || c.Enabled(r.Name, "docker") || !slices.Equal(v.Collectors, []string{"native"}) {
			t.Fatal("probe changed saved configuration")
		}
	}
	reopened := openServers(t, path, false)
	if v := serverView(t, reopened, r.Name); len(v.SourceStatus) != 0 || !slices.Equal(v.Services, []string{"ssh"}) {
		t.Fatal("probe persisted a status or a source")
	}
}

func TestSSHSourceLifecycle(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	c := openServers(t, path, false)
	r := sshServer()
	configure(t, c, "create", r, nil)
	disabledServers(t, c, "web/portal")
	target := sourceTarget(t, c, r.Name, "docker.service", "mosquitto.service")
	key := serverView(t, c, r.Name).PublicKey
	if err := sourceAction(c, r, "probe_source", "docker"); err != nil {
		t.Fatal(err)
	}
	probe := sourceInput(t, c, target, "docker")
	prev := c.Hosts()
	changed := c.Changes()
	override := r
	override.Address, override.Account, override.Fingerprint = "10.0.0.99", "other", ""
	if err := sourceAction(c, override, "enable_source", "docker"); err != nil {
		t.Fatal(err)
	}
	v := serverView(t, c, r.Name)
	if changed == c.Changes() || !c.Enabled(r.Name, "docker") || !c.Enabled(r.Name, "ssh") || c.Enabled("web", "portal") ||
		c.Enabled(r.Name, "mqtt") || !slices.Equal(prev[r.Name].Inputs(), []string{"native"}) || !slices.Equal(v.Collectors, []string{"native", "docker"}) {
		t.Fatal("activation changed unrelated sources or old snapshot")
	}
	if v.Address != r.Address || v.Account != r.Account || v.Fingerprint != r.Fingerprint || v.PublicKey != key ||
		v.Connection == nil || v.Connection.State != "online" || v.RunningServices == nil || c.Targets()[r.Name].Generation != target.Generation {
		t.Fatal("source activation changed SSH identity or interrupted inventory")
	}
	in := sourceInput(t, c, target, "docker")
	if in.Start < 1 || !in.Probe.IsZero() || !c.Reading(target, in) || c.ReportInput(target, probe, "ready", "late") ||
		sourceAction(c, r, "probe_source", "docker") == nil || sourceAction(c, r, "enable_source", "docker") == nil {
		t.Fatal("activation did not supersede probe or permitted duplicate setup")
	}
	if !c.ReportInput(target, in, "error", "denied") || serverView(t, c, r.Name).SourceStatus["docker"].State != "error" ||
		!c.ReportInput(target, in, "online", "ok") || serverView(t, c, r.Name).SourceStatus["docker"].State != "online" {
		t.Fatal("source did not recover from permission error")
	}
	disabledServers(t, c, r.Name+"/ssh")
	if len(c.Targets()) != 1 || !c.Reading(target, in) || len(c.SSHInputs(target)) != 1 || serverView(t, c, r.Name).RunningServices == nil {
		t.Fatal("turning off SSH events disabled Docker or restarted its cursor")
	}
	c = openServers(t, path, false)
	if v := serverView(t, c, r.Name); len(v.SourceStatus) != 0 || v.PublicKey != key || c.Enabled(r.Name, "ssh") {
		t.Fatal("live status persisted or identity and switches changed")
	}
	target = sourceTarget(t, c, r.Name, "docker.service")
	if sourceInput(t, c, target, "docker") != in {
		t.Fatal("active source lost its checkpoint generation after restart")
	}
	disabledServers(t, c, r.Name+"/docker")
	if c.Reading(target, in) || c.ReportInput(target, in, "online", "late") || c.Enabled(r.Name, "docker") {
		t.Fatal("disabled source accepted a late result")
	}
	c = openServers(t, path, false)
	target = sourceTarget(t, c, r.Name, "docker.service")
	if c.Enabled(r.Name, "docker") || !slices.Contains(serverView(t, c, r.Name).Collectors, "docker") {
		t.Fatal("disabled source switch lost after restart")
	}
	disabledServers(t, c)
	fresh := sourceInput(t, c, target, "docker")
	if fresh.Start <= in.Start || c.ReportInput(target, in, "online", "old activation") || !c.Reading(target, fresh) {
		t.Fatal("reactivation reused previous checkpoint or accepted stale input")
	}
	disabledServers(t, c, r.Name)
	if c.ReportInput(target, fresh, "online", "late") || len(c.SSHInputs(target)) != 0 || len(serverView(t, c, r.Name).SourceStatus) != 0 {
		t.Fatal("disabled host still receiving source reports")
	}
}

func TestSourcePreservesPasswordAndRejectsLateProbe(t *testing.T) {
	c := openServers(t, "", false)
	r := sshServer()
	r.SSHAuth = "password"
	pw := "test-only"
	if err := passwordChange(c, r, "create", &pw); err != nil {
		t.Fatal(err)
	}
	disabledServers(t, c)
	target := sourceTarget(t, c, r.Name, "fail2ban.service", "k3s.service")
	if err := sourceAction(c, r, "enable_source", "fail2ban"); err != nil {
		t.Fatal(err)
	}
	got := c.Targets()[r.Name]
	if got.LoginRevision != target.LoginRevision || got.Password != pw || got.Fingerprint != target.Fingerprint {
		t.Fatal("reader switch changed password binding")
	}
	if err := sourceAction(c, r, "probe_source", "kubernetes"); err != nil {
		t.Fatal(err)
	}
	probe := sourceInput(t, c, target, "kubernetes")
	r = serverView(t, c, r.Name).Registration
	configure(t, c, "update", r, nil)
	disabledServers(t, c)
	if c.ReportInput(target, probe, "ready", "late") || len(c.SSHInputs(target)) != 0 {
		t.Fatal("edited target accepted previous login's probe")
	}
}

func TestCollectorDiscoveredSources(t *testing.T) {
	c := openServers(t, "", false)
	r := windowsCollector()
	configure(t, c, "create", r, nil)
	configure(t, c, "enroll", r, serverCA(t))
	disabledServers(t, c, r.Name+"/ipban")
	der := c.Certificates()[0]
	units := []string{"com.docker.service", "IPBan", "TermService"}
	if c.ReportCollectorServices(r.Name, []byte("wrong"), units, false) || !c.ReportCollectorServices(r.Name, der, units, false) {
		t.Fatal("incorrect certificate check")
	}
	v := serverView(t, c, r.Name)
	if v.DetectedSources["TermService"] != "rdp" || v.DetectedSources["IPBan"] != "ipban" || v.DetectedSources["com.docker.service"] != "docker" {
		t.Fatal("incorrect Windows source mapping")
	}
	if sourceAction(c, r, "probe_source", "docker") == nil || sourceAction(c, r, "enable_source", "rdp") == nil {
		t.Fatal("collector allowed SSH probe or native source registration")
	}
	if err := sourceAction(c, r, "enable_source", "docker"); err != nil {
		t.Fatal(err)
	}
	h, ok := c.Collector(r.Name, der)
	if !ok || !bytes.Equal(c.Certificates()[0], der) || !slices.Contains(h.Inputs(), "docker") || !c.Enabled(r.Name, "docker") ||
		c.Enabled(r.Name, "ipban") || !c.Enabled(r.Name, "portal") || len(c.Targets()) != 0 || len(serverView(t, c, r.Name).SourceStatus) != 0 {
		t.Fatal("collector activation changed identity, switches or simulated a read")
	}
}
