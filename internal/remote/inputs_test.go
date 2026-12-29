// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package remote

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"feuerwache.local/monitor/internal/control"
	"feuerwache.local/monitor/internal/event"
	"feuerwache.local/monitor/internal/policy"
	"golang.org/x/crypto/ssh"
)

func TestDockerBrokerDiscoveryWithoutLogAccess(t *testing.T) {
	cfg, err := control.Open("", nil, "", false)
	if err != nil {
		t.Fatal(err)
	}
	reg := control.Registration{
		Host:   policy.Host{Name: "edge", Platform: "linux", Allow: []policy.Grant{}},
		Method: "ssh", Address: "10.1.2.3", Port: 22, Account: "reader",
		Fingerprint: ssh.FingerprintSHA256(testSigner(t).PublicKey()),
	}
	change := func(op, source string) {
		t.Helper()
		if _, err := cfg.Configure(control.ServerChange{Revision: cfg.View().Revision, Operation: op, Server: reg, Source: source}, nil); err != nil {
			t.Fatal(err)
		}
	}
	change("create", "")
	if err := cfg.Update(control.Patch{Revision: cfg.View().Revision, Disabled: &[]string{}}); err != nil {
		t.Fatal(err)
	}
	target := cfg.Targets()[reg.Name]
	if _, err := cfg.ReportSSH(target, false, "online", "ok"); err != nil || !cfg.ReportSSHServices(target, []string{"docker.service"}, false) {
		t.Fatal("unavailable SSH inventory", err)
	}
	readers := func() map[control.SSHInput]*inputReader {
		result := make(map[control.SSHInput]*inputReader)
		for _, in := range cfg.SSHInputs(target) {
			result[in] = &inputReader{in: in, failure: "unreadable"}
		}
		return result
	}
	queries := 0
	execute := func(ctx context.Context, cmd string) ([]byte, error) {
		queries++
		if strings.Contains(cmd, "sudo") || strings.Contains(cmd, "/usr/bin/docker ") || !strings.Contains(cmd, "/usr/bin/ps -ww -C mosquitto") {
			t.Fatal("discovery requested privileges or used an unexpected command")
		}
		return []byte("1\n"), nil
	}
	change("probe_source", "docker")
	probeDockerMQTT(t.Context(), cfg, target, readers(), execute)
	if queries != 0 {
		t.Fatal("one-shot log probe performed discovery")
	}
	change("enable_source", "docker")
	active := readers()
	probeDockerMQTT(t.Context(), cfg, target, active, execute)
	v := cfg.Servers()[0].RunningServices
	if queries != 1 || v == nil || len(v.Docker) != 1 || v.Docker[0] != "mqtt" || cfg.Enabled(reg.Name, "mqtt") {
		t.Fatal("broker not offered as optional reader", v)
	}
	change("probe_source", "mqtt")
	off := []string{"edge/docker"}
	if err := cfg.Update(control.Patch{Revision: cfg.View().Revision, Disabled: &off}); err != nil {
		t.Fatal(err)
	}
	probeDockerMQTT(t.Context(), cfg, target, active, execute)
	if queries != 1 || len(cfg.Servers()[0].RunningServices.Docker) > 0 {
		t.Fatal("stale worker ran after deactivation")
	}
}

func TestDockerProbeHasNoSideEffects(t *testing.T) {
	saved := filepath.Join(t.TempDir(), "existing")
	if err := os.WriteFile(saved, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	target := control.Target{Name: "gw", Platform: "linux"}
	for _, denied := range []bool{false, true} {
		r := inputReader{in: control.SSHInput{Kind: "docker", Probe: time.Now()}, path: saved}
		calls := 0
		_, err := r.poll(t.Context(), target, func(_ context.Context, cmd string) ([]byte, error) {
			calls++
			if calls == 1 && strings.Contains(cmd, "/var/log/arguswacht/docker.jsonl") ||
				calls == 2 && strings.Contains(cmd, "/var/log/smart-psa/docker.jsonl") {
				return []byte("missing\n"), nil
			}
			if !strings.Contains(cmd, "/usr/bin/docker ") || strings.Contains(cmd, "sudo") {
				t.Fatal("unexpected access")
			}
			if denied {
				return nil, errors.New("sensitive")
			}
			return []byte("1760000000.000000000\n"), nil
		}, nil, nil)
		if calls != 3 || (err != nil) != denied || err != nil && strings.Contains(r.errorText("linux", err), "sensitive") {
			t.Fatal(calls, err)
		}
		if data, err := os.ReadFile(saved); err != nil || string(data) != "old" {
			t.Fatal("probe touched cursor")
		}
	}
}

func TestDockerSSHExportSelection(t *testing.T) {
	const primary = "/var/log/arguswacht/docker.jsonl"
	const legacy = "/var/log/smart-psa/docker.jsonl"
	for _, tc := range []struct {
		currentMissing, denied bool
		want                   string
	}{
		{false, false, primary}, {true, false, legacy},
		{false, true, primary}, {true, true, legacy},
	} {
		reader := inputReader{in: control.SSHInput{Kind: "docker", Probe: time.Now()}}
		attempts := 0
		_, err := reader.poll(t.Context(), control.Target{Platform: "linux"}, func(_ context.Context, cmd string) ([]byte, error) {
			attempts++
			if attempts == 1 && tc.currentMissing && strings.Contains(cmd, primary) {
				return []byte("missing\n"), nil
			}
			if !strings.Contains(cmd, tc.want) || strings.Contains(cmd, "/usr/bin/docker ") {
				t.Fatal("unexpected fallback after a read error")
			}
			if tc.denied {
				return nil, os.ErrPermission
			}
			return []byte("size 0\n"), nil
		}, nil, nil)
		text := reader.description("linux")
		if err != nil {
			text = reader.errorText("linux", err)
		}
		if (err != nil) != tc.denied || !strings.Contains(text, tc.want) || reader.dockerCLI ||
			attempts != 1 && !tc.currentMissing || attempts != 2 && tc.currentMissing {
			t.Fatalf("unexpected selection %q after %d attempts", text, attempts)
		}
	}
}

func TestDockerExportActivationAndResume(t *testing.T) {
	const row = "{\"Type\":\"container\",\"Action\":\"exec_start: secret\",\"Actor\":{\"ID\":\"abc\"},\"time\":1760000000}\n"
	target := control.Target{Name: "gw", Platform: "linux"}
	path := filepath.Join(t.TempDir(), "state", "docker.cursor")
	contents := "previous\n"
	exec := func(_ context.Context, cmd string) ([]byte, error) {
		if !strings.Contains(cmd, "docker.jsonl") {
			t.Fatal("used the Docker socket despite readable export")
		}
		return []byte(fmt.Sprintf("size %d\n%s", len(contents), contents)), nil
	}
	n := 0
	accept := func(_ context.Context, host string, e event.Record) error {
		n++
		if host != "gw" || e.Action != "exec_start" || e.Service != "docker" || strings.Contains(fmt.Sprint(e), "secret") {
			t.Fatal("wrong record")
		}
		return nil
	}
	poll := func(epoch int, active bool) error {
		r := inputReader{path: path, in: control.SSHInput{Kind: "docker", Start: epoch}}
		_, err := r.poll(t.Context(), target, exec, accept, func() bool { return active })
		return err
	}
	if err := poll(3, true); err != nil || n != 0 {
		t.Fatal("first read", err)
	}
	contents += row
	if err := poll(3, false); !errors.Is(err, context.Canceled) || n != 0 {
		t.Fatal("processed after disable", err)
	}
	if err := poll(3, true); err != nil || n != 1 {
		t.Fatal("lost event", err)
	}
	if err := poll(3, true); err != nil || n != 1 {
		t.Fatal("duplicate event", err)
	}
	contents += row
	if err := poll(5, true); err != nil || n != 1 {
		t.Fatal("replayed paused window", err)
	}
}
