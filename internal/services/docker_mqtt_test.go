// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package services

import (
	"context"
	"errors"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"
)

// Exercise the real on-host filters with static samples in place of ps and
// Docker. Neither the host process list nor a running Docker daemon is used.
func TestDockerMQTTFilters(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Linux shell filters")
	}
	id := strings.Repeat("12abcdef", 8)
	scope := "0::/system.slice/docker-" + id + ".scope"
	for _, tc := range []struct {
		name, query, sample, want string
	}{
		{"systemd", mqttPSQuery, " Ssl  mosquitto  " + scope, "1"},
		{"cgroupfs", mqttPSQuery, "R+ mosquitto 9:cpu,cpuacct:/docker/" + id + ",8:memory:/", "1"},
		{"host service", mqttPSQuery, "S mosquitto 0::/system.slice/mosquitto.service", "0"},
		{"hidden", mqttPSQuery, "S mosquitto -", "0"},
		{"zombie", mqttPSQuery, "Zs mosquitto " + scope, "0"},
		{"stopped", mqttPSQuery, "T mosquitto " + scope, "0"},
		{"other process", mqttPSQuery, "S mosquitto_pub " + scope, "0"},
		{"short ID", mqttPSQuery, "S mosquitto 0::/docker/" + id[:12], "0"},
		{"invalid ID", mqttPSQuery, "S mosquitto 0::/docker/" + id[1:] + "x", "0"},
		{"wrong scope", mqttPSQuery, "S mosquitto " + scope + ".service", "0"},
		{"other runtime", mqttPSQuery, "S mosquitto 0::/containerd/" + id, "0"},
		{"empty", mqttCLIQuery, "", "0"},
		{"tag", mqttCLIQuery, "nginx:latest proxy\neclipse-mosquitto:2.0.22 private", "1"},
		{"registry", mqttCLIQuery, "registry.example:5000/team/emqx:5 private", "1"},
		{"digest", mqttCLIQuery, "vernemq/vernemq@sha256:" + id + " private", "1"},
		{"community", mqttCLIQuery, "hivemq/hivemq-ce private", "1"},
		{"custom image", mqttCLIQuery, "custom:2 mqtt-broker", "1"},
		{"compose", mqttCLIQuery, "custom:2 portal-staging-mqtt-broker-1", "1"},
		{"compose v1", mqttCLIQuery, "custom:2 site_mqtt_broker_11", "1"},
		{"unrelated", mqttCLIQuery, "emqx/exporter mqtt-exporter-1\nmosquitto-exporter notmqtt-1\nother:hivemq other\nmy-eclipse-mosquitto private", "0"},
		{"not broker", mqttCLIQuery, "custom:2 portal-staging-mqtt-broker-sidecar-1\ncustom:2 misc-mosquitto-client-1", "0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, filter, ok := strings.Cut(tc.query, mqttFilter)
			if !ok {
				t.Fatal("filter missing")
			}
			query := mqttStart + "/bin/cat" + mqttFilter + filter
			cmd := exec.CommandContext(t.Context(), "/bin/sh", "-c", query)
			if tc.sample != "" {
				cmd.Stdin = strings.NewReader(tc.sample + "\n")
			}
			if out, err := cmd.CombinedOutput(); err != nil || string(out) != tc.want+"\n" {
				t.Fatalf("unexpected filter output %q, err=%v", out, err)
			}
		})
	}
	for _, sample := range []string{"eclipse-mosquitto\n", strings.Repeat("nginx\n", 2049), strings.Repeat("x", 8193) + "\n"} {
		producer := "/bin/cat"
		if sample == "eclipse-mosquitto\n" {
			producer += " && false"
		}
		cmd := exec.CommandContext(t.Context(), "/bin/sh", "-c", mqttStart+producer+mqttFilter+mqttResult)
		cmd.Stdin = strings.NewReader(sample)
		if out, err := cmd.CombinedOutput(); err == nil || len(out) != 0 {
			t.Fatal("accepted incomplete or oversized sample")
		}
	}
}

func TestRemoteDockerMQTT(t *testing.T) {
	if mqttProcesses != "/usr/bin/ps -ww -C mosquitto -o stat=,comm=,cgroup=" ||
		mqttContainers != "/usr/bin/docker --host unix:///var/run/docker.sock ps --filter status=running --format '{{.Image}} {{.Names}}'" ||
		!strings.Contains(mqttStart, "/usr/bin/env -i ") {
		t.Fatal("unexpected inventory scope")
	}
	for _, tc := range []struct {
		name           string
		cli            bool
		reply          string
		ps             string
		running, known bool
	}{
		{"ps visible", false, "", "1\n", true, true},
		{"ps inconclusive", false, "", "0\n", false, false},
		{"ps invalid", false, "", "1\n0\n", false, false},
		{"cli positive", true, "1\n", "", true, true},
		{"cli negative", true, "0\n", "0\n", false, true},
		{"cli custom image and service", true, "0\n", "1\n", true, true},
		{"cli error", true, "", "1\n", true, true},
		{"cli malformed", true, "1\nextra", "0\n", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			running, known := RemoteDockerMQTT(t.Context(), func(ctx context.Context, cmd string) ([]byte, error) {
				if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > probeTimeout {
					t.Fatal("unbounded query")
				}
				calls++
				if tc.cli && calls == 1 {
					if cmd != mqttCLIQuery {
						t.Fatal("expected scoped Docker query")
					}
					if tc.reply == "" {
						return []byte("0\n"), errors.New("unavailable")
					}
					return []byte(tc.reply), nil
				}
				if tc.ps == "" || cmd != mqttPSQuery {
					t.Fatal("unexpected inventory query")
				}
				return []byte(tc.ps), nil
			}, tc.cli)
			wantCalls := 1
			if tc.cli && tc.ps != "" {
				wantCalls++
			}
			if calls != wantCalls || running != tc.running || known != tc.known {
				t.Fatalf("calls=%d running=%t known=%t", calls, running, known)
			}
		})
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if running, known := RemoteDockerMQTT(ctx, func(context.Context, string) ([]byte, error) {
		t.Fatal("executed after cancellation")
		return nil, nil
	}, true); running || known {
		t.Fatal("unexpected cancelled result")
	}
	if running, known := LocalDockerMQTT(ctx); running || known {
		t.Fatal("unexpected local result")
	}
}
