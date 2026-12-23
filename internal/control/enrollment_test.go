// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package control

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"feuerwache.local/monitor/internal/identity"
)

func clientLeaf(t *testing.T, name string) []byte {
	t.Helper()
	cert, err := identity.NewCollector(name)
	if err != nil {
		t.Fatal(err)
	}
	return cert.Leaf.Raw
}

func TestAcceptCollectorAndPreview(t *testing.T) {
	const name = "station"
	path := filepath.Join(t.TempDir(), "settings.json")
	c := openServers(t, path, false)
	disabledServers(t, c, "win")
	sources := []string{"native", "json", "docker", "nginx"}
	der := clientLeaf(t, name)
	revision, changed := c.View().Revision, c.Changes()
	if err := c.AcceptCollector(revision, name, "linux", sources, bytes.Clone(der)); err != nil {
		t.Fatal(err)
	}
	sources[0] = "changed"
	host, trusted := c.Collector(name, der)
	if !trusted || !host.Adaptive() || host.Sensitivity != "normal" || host.Critical || len(host.Allow) != 0 ||
		!slices.Equal(host.Inputs(), []string{"native", "docker", "nginx"}) || host.Instance != revision+1 ||
		c.View().Revision != revision+1 || c.Changes() == changed ||
		!slices.Equal(c.View().Disabled, []string{name, name + "/docker", name + "/nginx", "win"}) {
		t.Fatal("collector was not atomically registered with disabled monitoring and adaptive defaults")
	}
	if c.PreviewCollectorServices(name, []byte("wrong"), nil, false) || c.ReportCollectorServices(name, der, nil, false) {
		t.Fatal("wrong pin or ordinary report accepted before activation")
	}
	names := []string{"docker.service", "ssh.service"}
	changed = c.Changes()
	if !c.PreviewCollectorServices(name, der, names, false) || c.PreviewCollectorServices(name, der, nil, true) ||
		c.Changes() != changed || c.AvailabilityStart(name) != 0 || c.WebStart(name, "nginx") != 0 {
		t.Fatal("preview was lost, accepted twice or affected live monitoring")
	}
	names[0] = "changed"
	view := serverView(t, c, name)
	v := view.RunningServices
	if !view.Managed || !view.Enrolled || v == nil || v.State != "preview" || v.Message == "" ||
		v.LastSuccess == nil || !v.LastSuccess.Equal(v.Time) || !slices.Equal(v.Names, []string{"docker.service", "ssh.service"}) ||
		view.DetectedSources["docker.service"] != "docker" || view.DetectedSources["ssh.service"] != "ssh" {
		t.Fatal("missing standalone inventory or source hints")
	}
	v.Names[0] = "changed"
	if serverView(t, c, name).RunningServices.Names[0] != "docker.service" {
		t.Fatal("dashboard mutation changed preview")
	}
	body, err := os.ReadFile(path)
	if err != nil || bytes.Contains(body, []byte("docker.service")) || bytes.Contains(body, []byte("PRIVATE KEY")) {
		t.Fatal("settings contained client secrets or service names")
	}
	reloaded := openServers(t, path, false)
	if _, ok := reloaded.Collector(name, der); !ok || serverView(t, reloaded, name).RunningServices != nil ||
		reloaded.PreviewCollectorServices(name, der, nil, false) {
		t.Fatal("restart lost the new registration or retained a preview")
	}
	disabledServers(t, c, name+"/docker", name+"/nginx", "win")
	if !c.Enabled(name, "ssh") || c.Enabled(name, "docker") || c.Enabled(name, "nginx") ||
		serverView(t, c, name).RunningServices != nil || !c.Availability()[name].Services["ssh"].At.IsZero() ||
		!c.ReportCollectorServices(name, der, []string{"ssh.service"}, false) || !c.Availability()[name].Services["ssh"].Running {
		t.Fatal("activation reused preview observations or bypassed source switches")
	}
	disabledServers(t, c, name)
	if c.PreviewCollectorServices(name, der, nil, false) || serverView(t, c, name).RunningServices != nil {
		t.Fatal("deactivation restored preview access")
	}
}

func TestAcceptCollectorGuards(t *testing.T) {
	c := openServers(t, "", false)
	demo := openServers(t, "", true)
	configure(t, c, "create", sshServer(), nil)
	const name = "station"
	der := clientLeaf(t, name)
	for _, invalid := range []struct {
		cfg            *Control
		name, platform string
		sources        []string
		cert           []byte
	}{
		{demo, name, "linux", nil, der},
		{c, "win", "windows", nil, clientLeaf(t, "win")},
		{c, "linux-1", "linux", nil, clientLeaf(t, "linux-1")},
		{c, name, "linux", nil, nil},
		{c, name, "linux", nil, clientLeaf(t, "wrong")},
		{c, name, "invalid", nil, der},
		{c, name, "linux", []string{"ipban"}, der},
		{c, name, "windows", []string{"fail2ban"}, der},
		{c, name, "windows", []string{"native", "unknown"}, der},
		{c, name, "linux", []string{"native", "native"}, der},
		{c, name, "linux", []string{"json"}, der},
	} {
		cfg := invalid.cfg
		revision, changed := cfg.View().Revision, cfg.Changes()
		if err := cfg.AcceptCollector(revision, invalid.name, invalid.platform, invalid.sources, invalid.cert); err == nil ||
			cfg.Changes() != changed || len(cfg.Certificates()) != 0 || len(cfg.previews) != 0 {
			t.Fatalf("unexpected registration of %q (%s, %v)", invalid.name, invalid.platform, invalid.sources)
		}
	}
	revision := c.View().Revision
	if err := c.AcceptCollector(revision-1, name, "linux", nil, der); !errors.Is(err, ErrConflict) {
		t.Fatal("accepted a stale approval")
	}
	c.path = t.TempDir()
	if err := c.AcceptCollector(revision, name, "linux", nil, der); err == nil || len(c.Certificates()) != 0 || c.View().Revision != revision || len(c.previews) != 0 {
		t.Fatal("persistence failure partially registered a collector")
	}
	c.path = ""
	if err := c.AcceptCollector(revision, name, "windows", nil, der); err != nil {
		t.Fatal(err)
	}
	if err := c.AcceptCollector(revision+1, name, "windows", nil, clientLeaf(t, name)); err == nil {
		t.Fatal("replaced existing collector")
	}
	if !c.PreviewCollectorServices(name, der, []string{"ignored"}, true) || c.PreviewCollectorServices(name, der, nil, false) {
		t.Fatal("failed inventory must consume its one-time slot")
	}
	v := serverView(t, c, name).RunningServices
	if v == nil || v.State != "preview_error" || v.LastSuccess != nil || len(v.Names) != 0 || v.Message == "" {
		t.Fatal("failed preview exposed untrusted service data")
	}
	configure(t, c, "update", serverView(t, c, name).Registration, nil)
	if serverView(t, c, name).RunningServices != nil || c.PreviewCollectorServices(name, der, nil, false) {
		t.Fatal("registration change retained the preview")
	}
	configure(t, c, "remove", serverView(t, c, name).Registration, nil)
	if err := c.AcceptCollector(c.View().Revision, name, "linux", []string{"docker"}, der); err != nil {
		t.Fatal(err)
	}
	if c.PreviewCollectorServices(name, der, nil, false) || !slices.Equal(serverView(t, c, name).Collectors, []string{"docker"}) {
		t.Fatal("unexpected access to native inventory")
	}
}

func TestPendingInventoryRequiresOriginalRegistration(t *testing.T) {
	const name = "station"
	c := openServers(t, "", false)
	der := clientLeaf(t, name)
	accept := func() {
		t.Helper()
		if err := c.AcceptCollector(c.View().Revision, name, "linux", []string{"native", "mqtt"}, der); err != nil {
			t.Fatal(err)
		}
	}
	accept()
	disabledServers(t, c, name, name+"/mqtt", "win")
	if !c.PreviewCollectorServices(name, der, nil, false) {
		t.Fatal("an unrelated setting invalidated the inventory")
	}
	disabledServers(t, c, name, name+"/ssh", name+"/mqtt", "win")
	if serverView(t, c, name).RunningServices != nil {
		t.Fatal("source changes retained the initial inventory")
	}
	r := serverView(t, c, name).Registration
	configure(t, c, "remove", r, nil)
	accept()
	configure(t, c, "remove", r, nil)
	if _, ok := c.previews[name]; ok {
		t.Fatal("removed host retained preview access")
	}
	accept()
	newDER := clientLeaf(t, name)
	if err := c.PairCollector(c.View().Revision, name, newDER); err != nil {
		t.Fatal(err)
	}
	if c.PreviewCollectorServices(name, der, nil, false) || c.PreviewCollectorServices(name, newDER, nil, false) {
		t.Fatal("certificate rotation retained or granted initial inventory access")
	}
}
