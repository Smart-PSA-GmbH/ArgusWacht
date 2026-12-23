// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package monitor

import (
	"context"
	"testing"
	"time"

	"feuerwache.local/monitor/internal/flow"
	"feuerwache.local/monitor/internal/incidents"
	"feuerwache.local/monitor/internal/policy"
	"feuerwache.local/monitor/internal/provider"
)

func TestProviderStatusRouting(t *testing.T) {
	for _, initial := range []string{"degraded", "outage"} {
		var messages, alarms []flow.Alert
		cfg := &fakeSettings{send: captureAlerts(&alarms), messenger: captureAlerts(&messages)}
		m := archivedMonitor(t, t.TempDir(), testHosts, cfg)
		start := time.Now().UTC()
		for i, s := range []string{"unknown", "maintenance", initial, "escalated", "operational"} {
			m.ProviderStatus(t.Context(), provider.Change{ID: "ise", Name: "iSE", Status: s, At: start.Add(time.Duration(i) * 5 * time.Minute)})
		}
		p, err := m.archive.List(t.Context(), incidents.Filter{Level: "all"})
		if err != nil || len(p.Items) != 3 || p.Items[0].Rule != "provider_recovered" || p.Items[0].Risk != "low" || p.Items[1].Rule != "provider_escalation" || p.Items[1].Risk != "critical" || p.Items[2].Rule != "provider_unavailable" || p.Items[2].Risk != "high" {
			t.Fatalf("unexpected provider events: %+v err=%v", p.Items, err)
		}
		if len(m.history) != 0 || len(m.paths) != 0 {
			t.Fatal("provider report entered login history")
		}
		if len(alarms) != 1 || len(messages) != 1 || alarms[0].IncidentID == messages[0].IncidentID || alarms[0].Serial != alarms[0].IncidentID || messages[0].Host != "Anbieter · iSE" || messages[0].Service != "provider" || p.Items[1].Alarm != "accepted" || p.Items[2].Messenger != "accepted" {
			t.Fatalf("unexpected routes: %+v, %+v", alarms, messages)
		}
		checkWarning(t, messages[0], "provider_unavailable")
	}
}

func TestProviderCustomRoutesAndCriticalFallback(t *testing.T) {
	var messages []flow.Alert
	rules, err := policy.Rules(nil).With(policy.Rules{
		"provider_unavailable": {Route: "local"},
		"provider_escalation":  {Route: "both", Threshold: 15},
		"provider_recovered":   {Route: "messenger"},
	})
	if err != nil {
		t.Fatal(err)
	}
	cfg := testRules{&fakeSettings{send: func(context.Context, flow.Alert) error { return flow.Rejected(503) }, messenger: captureAlerts(&messages)}, rules}
	m := archivedMonitor(t, t.TempDir(), testHosts, cfg)
	fallback := new(localCapture)
	m.Fallback = fallback
	for _, s := range []string{"degraded", "escalated", "operational"} {
		m.ProviderStatus(t.Context(), provider.Change{ID: "groupalarm", Name: "GroupAlarm", Status: s, At: time.Now()})
	}
	if len(messages) != 2 || len(fallback.rules) != 1 || fallback.rules[0] != "provider_escalation" || !fallback.rejected || fallback.ids[0] != messages[0].IncidentID {
		t.Fatalf("unexpected custom delivery: %+v, %+v", messages, fallback)
	}
	checkWarning(t, messages[0], "provider_escalation")
	checkWarning(t, messages[1], "provider_recovered")
}

func TestProviderOverrideTakesPrecedenceOverGlobalRules(t *testing.T) {
	var messages, alarms []flow.Alert
	cfg := testRules{&fakeSettings{send: captureAlerts(&alarms), messenger: captureAlerts(&messages)}, policy.Rules{
		"provider_unavailable": {Route: "local"},
		"provider_escalation":  {Route: "local", Threshold: 30},
	}}
	m := archivedMonitor(t, t.TempDir(), testHosts, cfg)
	custom := policy.Rules{
		"provider_unavailable": {Route: "messenger"},
		"provider_escalation":  {Route: "alarm", Threshold: 5},
		"provider_recovered":   {Route: "local"},
	}
	for i, status := range []string{"outage", "escalated", "operational"} {
		at := time.Now().UTC().Add(time.Duration(i) * time.Minute * 5)
		m.ProviderStatus(t.Context(), provider.Change{ID: "alamos", Name: "Alamos", At: at, Status: status, Rules: custom})
		m.ProviderStatus(t.Context(), provider.Change{ID: "ise", Name: "iSE", At: at, Status: status})
	}
	if len(messages) != 1 || len(alarms) != 1 || messages[0].Host != "Anbieter · Alamos" || alarms[0].Host != messages[0].Host || messages[0].Reason != "provider_unavailable" || alarms[0].Reason != "provider_escalation" {
		t.Fatalf("unexpected delivery: %+v %+v", messages, alarms)
	}
}
