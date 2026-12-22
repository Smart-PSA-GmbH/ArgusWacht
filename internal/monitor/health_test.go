// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package monitor

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"feuerwache.local/monitor/internal/flow"
	"feuerwache.local/monitor/internal/policy"
)

func TestSourceStatusRoutes(t *testing.T) {
	for _, route := range []string{"local", "alarm", "messenger", "both"} {
		t.Run(route, func(t *testing.T) {
			var alarms, messages []flow.Alert
			rules, err := policy.Rules(nil).With(policy.Rules{"source_unavailable": {Route: route}})
			if err != nil {
				t.Fatal(err)
			}
			cfg := testRules{&fakeSettings{send: captureAlerts(&alarms), messenger: captureAlerts(&messages)}, rules}
			var out bytes.Buffer
			m, err := New(testHosts, slog.New(slog.NewJSONHandler(&out, nil)), t.TempDir(), cfg, nil)
			if err != nil {
				t.Fatal(err)
			}
			at := time.Now()
			m.SourceStatus(t.Context(), "host", "native", "missing", at)
			m.SourceStatus(t.Context(), "host", "native", "online", at.Add(time.Second))
			m.SourceStatus(t.Context(), "host", "native", "error", at.Add(2*time.Second))
			if len(alarms) != map[string]int{"alarm": 2, "both": 2}[route] || len(messages) != map[string]int{"messenger": 2, "both": 2}[route] {
				t.Fatalf("route %s sent %d alarms, %d messages", route, len(alarms), len(messages))
			}
			if len(m.history) != 0 || len(m.paths) != 0 || !strings.Contains(out.String(), "source_recovered") {
				t.Fatal("missing local recovery or unexpected security history")
			}
			if len(alarms) == 2 && (alarms[0].Serial != alarms[0].IncidentID || alarms[0].Serial == alarms[1].Serial || alarms[1].Reason != "source_unavailable") {
				t.Fatal("expected a separate button incident for each outage")
			}
			for i, a := range messages {
				checkWarning(t, a, "source_unavailable")
				if route == "both" && a.IncidentID != alarms[i].IncidentID {
					t.Fatal("channels did not share the incident ID")
				}
			}
		})
	}
}

func TestSourceStatusRecoveryOnlyAndDisabledSources(t *testing.T) {
	var sent []flow.Alert
	cfg := testRules{&fakeSettings{send: captureAlerts(&sent), messenger: captureAlerts(&sent)}, policy.Rules{"source_recovered": {Route: "messenger"}}}
	m, err := New(testHosts, logger, t.TempDir(), cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Now()
	for _, status := range []string{"disabled", "waiting", "missing", "offline", "error", "invalid"} {
		m.SourceStatus(t.Context(), "host", "native", status, at)
	}
	cfg.disabled = "host/ssh"
	m.SourceStatus(t.Context(), "host", "native", "online", at)
	m.SourceStatus(t.Context(), "host", "mqtt", "online", at)
	m.SourceStatus(t.Context(), "unknown", "native", "online", at)
	if len(sent) != 0 {
		t.Fatal("local defaults, disabled or unknown source caused delivery")
	}
	cfg.disabled = "win/rdp"
	m.SourceStatus(t.Context(), "win", "native", "online", at)
	if len(sent) != 1 || sent[0].Service != "native" || sent[0].Action != "online" {
		t.Fatalf("missing grouped Windows recovery: %+v", sent)
	}
	checkWarning(t, sent[0], "source_recovered")
}

func TestSourceStatusUncertainHTTPAndPreview(t *testing.T) {
	count := 0
	cfg := testRules{&fakeSettings{send: func(context.Context, flow.Alert) error {
		count++
		return errors.New("test timeout")
	}}, policy.Rules{"source_unavailable": {Route: "both"}}}
	var out bytes.Buffer
	dir := t.TempDir()
	m, err := New(testHosts, slog.New(slog.NewJSONHandler(&out, nil)), dir, cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Now()
	for range 2 {
		m.SourceStatus(t.Context(), "host", "native", "offline", at)
	}
	files, err := os.ReadDir(dir)
	if err != nil || count != 1 || len(files) != 1 || !strings.HasSuffix(files[0].Name(), ".pending.json") ||
		!strings.Contains(out.String(), "Vorschau ohne Versand") {
		t.Fatalf("wrong pending/preview handling: %v %v %s", files, err, out.String())
	}
}
