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
)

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
			if calls == 1 && strings.Contains(cmd, "/var/log/smart-psa/docker.jsonl") {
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
		if calls != 2 || (err != nil) != denied || err != nil && strings.Contains(r.errorText("linux", err), "sensitive") {
			t.Fatal(calls, err)
		}
		if data, err := os.ReadFile(saved); err != nil || string(data) != "old" {
			t.Fatal("probe touched cursor")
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
