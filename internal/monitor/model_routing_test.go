// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package monitor

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"feuerwache.local/monitor/internal/behavior"
	"feuerwache.local/monitor/internal/event"
	"feuerwache.local/monitor/internal/flow"
	"feuerwache.local/monitor/internal/incidents"
	"feuerwache.local/monitor/internal/policy"
	"feuerwache.local/monitor/internal/transformer"
)

func latestRoutingEvent(t *testing.T, m *Monitor) incidents.Event {
	t.Helper()
	p, err := m.archive.List(t.Context(), incidents.Filter{Level: "all", Limit: 1})
	if err != nil || len(p.Items) != 1 || p.Pending != 0 {
		t.Fatalf("archive: %+v, %v", p, err)
	}
	return p.Items[0]
}

func TestAdaptiveTransformerPreservesPrivilegeRoute(t *testing.T) {
	training := strings.Repeat("keycloak.login.ok keycloak.login.ok\nkeycloak.role_assign.ok keycloak.role_assign.ok\n", 12)
	model, _, err := transformer.Train(t.Context(), strings.NewReader(training), 12, 42)
	if err != nil {
		t.Fatal(err)
	}
	host := testHosts["host"]
	host.Detection = "adaptive"
	hosts := policy.Hosts{"host": host}
	for _, primary := range []string{"alarm", "messenger", "local", "both"} {
		for _, modelRoute := range []string{"local", "messenger", "alarm", "both"} {
			t.Run(primary+"_"+modelRoute, func(t *testing.T) {
				var alarms, warnings []flow.Alert
				cfg := testRules{&fakeSettings{send: captureAlerts(&alarms), messenger: captureAlerts(&warnings)},
					policy.Rules{"privilege_change": {Route: primary}, "unusual_sequence": {Route: modelRoute}}}
				m := archivedMonitor(t, t.TempDir(), hosts, cfg)
				m.model = model
				e := event.Record{ID: "start", Time: time.Now().UTC(), Service: "keycloak", Action: "login", User: "ops", Success: true}
				emitArchived(t, m, "host", e)
				e.ID, e.Action, e.Time = "grant", "role_assign", e.Time.Add(time.Second)
				emitArchived(t, m, "host", e)
				emitArchived(t, m, "host", e)
				item := latestRoutingEvent(t, m)
				if item.Rule != "privilege_change" || item.Risk != "high" || item.Suppressed ||
					!strings.HasPrefix(item.Reason, "Ungeprüfte Änderung von Berechtigungen") ||
					!strings.Contains(item.Reason, "Ungewöhnliche Ereignisfolge") ||
					item.Analysis == nil || len(item.Analysis.Models) != 1 || !item.Analysis.Models[0].Unusual {
					t.Fatalf("lost primary rule or model evidence: %+v", item)
				}
				check := func(channel string, sent []flow.Alert, state string) {
					t.Helper()
					code, text := "privilege_change", "Ungeprüfte Änderung von Berechtigungen"
					if primary != channel && primary != "both" {
						if modelRoute != channel && modelRoute != "both" {
							if len(sent) != 0 || state != "" || item.Route == channel || item.Route == "both" {
								t.Fatalf("unexpected %s: %+v, %+v", channel, sent, item)
							}
							return
						}
						code, text = "unusual_sequence", "Ungewöhnliche Ereignisfolge"
					}
					if len(sent) != 1 || state != "accepted" || item.Route != channel && item.Route != "both" ||
						sent[0].Reason != code || sent[0].IncidentID != item.ID || !strings.Contains(sent[0].Message, text) {
						t.Fatalf("wrong %s: %+v, %+v", channel, sent, item)
					}
					if code == "unusual_sequence" && (strings.Contains(sent[0].Message, "Ungeprüfte Änderung") || !strings.Contains(item.Reason, "Regel „Ungewöhnliche Ereignisfolge“")) {
						t.Fatalf("incorrect model-only dispatch reason: %+v, %+v", sent, item)
					}
				}
				check("alarm", alarms, item.Alarm)
				check("messenger", warnings, item.Messenger)
			})
		}
	}
}

func TestModelAndPrimaryCooldownAfterRestart(t *testing.T) {
	for _, detection := range []string{"adaptive", "manual"} {
		t.Run(detection, func(t *testing.T) {
			testModelAndPrimaryCooldown(t, detection)
		})
	}
}

func testModelAndPrimaryCooldown(t *testing.T, detection string) {
	dir := t.TempDir()
	h := testHosts["host"]
	h.Detection = detection
	hosts := policy.Hosts{"host": h}
	var alarms, warnings []flow.Alert
	cfg := testRules{&fakeSettings{send: captureAlerts(&alarms), messenger: captureAlerts(&warnings)},
		policy.Rules{"ssh_key": {Route: "alarm"}, "unusual_sequence": {Route: "messenger"}}}
	scorer := &testPredictor{name: "sequence", size: 3, known: true, probability: 0.01}
	start := func() *Monitor {
		m := archivedMonitor(t, dir, hosts, cfg)
		m.model = scorer
		if err := m.restore(); err != nil {
			t.Fatal(err)
		}
		return m
	}
	m := start()
	base := time.Now().UTC().Add(-6 * time.Minute)
	emit := func(i int, rule, route string, suppressed bool) {
		t.Helper()
		e := allowedLogin("host", i)
		e.SSHKey = "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
		e.Time = base.Add(time.Duration(i) * time.Second)
		emitArchived(t, m, "host", e)
		item := latestRoutingEvent(t, m)
		if item.Rule != rule || item.Route != route || item.Suppressed != suppressed || !strings.HasPrefix(item.Reason, behavior.SSHKeyReason) {
			t.Fatalf("after %d seconds: %+v", i, item)
		}
	}
	emit(0, "ssh_key", "alarm", false)
	emit(1, "ssh_key", "messenger", false)
	if err := m.archive.Close(); err != nil {
		t.Fatal(err)
	}
	m = start()
	emit(2, "ssh_key", "both", true)
	emit(300, "ssh_key", "alarm", false)
	emit(301, "ssh_key", "messenger", false)
	if len(alarms) != 2 || len(warnings) != 2 || alarms[1].Reason != "ssh_key" || warnings[1].Reason != "unusual_sequence" {
		t.Fatalf("alarms %+v warnings %+v", alarms, warnings)
	}
}

func TestAdaptiveModelPreservesIndependentDeviation(t *testing.T) {
	for _, strong := range []bool{false, true} {
		t.Run(fmt.Sprint(strong), func(t *testing.T) {
			h := testHosts["win"]
			h.Detection = "adaptive"
			hosts := policy.Hosts{"win": h}
			var alarms, warnings []flow.Alert
			cfg := testRules{&fakeSettings{send: captureAlerts(&alarms), messenger: captureAlerts(&warnings)},
				policy.Rules{"behavior_change": {Route: "alarm"}, "unusual_sequence": {Route: "messenger"}}}
			m := archivedMonitor(t, t.TempDir(), hosts, cfg)
			m.model = &testPredictor{name: "sequence", size: 3, known: true, probability: 0.01}
			e := allowedLogin("win", 1)
			e.Device, e.Time = "DESK1", time.Now().UTC()
			emitArchived(t, m, "win", e)
			current := func() policy.Hosts { return hosts }
			id := m.store.View(current).Profiles[0].ID
			if err := m.store.Review(current, behavior.Change{Operation: "approve", IDs: []string{id}}); err != nil {
				t.Fatal(err)
			}
			e.ID, e.IP = "2", "10.1.2.1"
			if strong {
				e.Device = "DESK2"
			}
			emitArchived(t, m, "win", e)
			item := latestRoutingEvent(t, m)
			if len(warnings) != 1 || warnings[0].Reason != "unusual_sequence" || !strings.Contains(warnings[0].Message, "Ungewöhnliche Ereignisfolge") {
				t.Fatalf("model warning: %+v", warnings)
			}
			if strong {
				if item.Rule != "behavior_change" || len(alarms) != 1 || alarms[0].Reason != "behavior_change" || !strings.Contains(alarms[0].Message, "Ungewohntes Quellnetz") {
					t.Fatalf("independent deviation lost: %+v, %+v", item, alarms)
				}
			} else if item.Rule != "unusual_sequence" || len(alarms) != 0 {
				t.Fatalf("weak deviation promoted to independent alarm: %+v, %+v", item, alarms)
			}
		})
	}
}

func TestAdaptiveSharedChannelStaysSuppressedAndPreviewDoesNotHideLive(t *testing.T) {
	h := testHosts["host"]
	h.Detection = "adaptive"
	var alarms, warnings []flow.Alert
	cfg := testRules{&fakeSettings{send: captureAlerts(&alarms)},
		policy.Rules{"admin_action": {Route: "alarm"}, "unusual_sequence": {Route: "both"}}}
	m := archivedMonitor(t, t.TempDir(), policy.Hosts{"host": h}, cfg)
	m.model = &testPredictor{name: "sequence", size: 3, known: true, probability: 0.01}
	e := event.Record{Time: time.Now().UTC(), Service: "keycloak", Action: "user_update", User: "ops", Success: true}
	emit := func(id string) incidents.Event {
		t.Helper()
		e.ID = id
		e.Time = e.Time.Add(time.Second)
		emitArchived(t, m, "host", e)
		return latestRoutingEvent(t, m)
	}
	if first := emit("ordinary"); first.Rule != "admin_action" || first.Alarm != "accepted" || first.Messenger != "" {
		t.Fatal(first)
	}
	if second := emit("preview"); second.Route != "messenger" || second.Alarm != "" || second.Messenger != "preview" {
		t.Fatal(second)
	}
	cfg.messenger = captureAlerts(&warnings)
	if third := emit("live"); third.Route != "messenger" || third.Alarm != "" || third.Messenger != "accepted" {
		t.Fatal(third)
	}
	if fourth := emit("repeat"); !fourth.Suppressed || fourth.Alarm != "" || fourth.Messenger != "" {
		t.Fatal(fourth)
	}
	if len(alarms) != 1 || alarms[0].Reason != "admin_action" || len(warnings) != 1 || warnings[0].Reason != "unusual_sequence" {
		t.Fatalf("alarms %+v warnings %+v", alarms, warnings)
	}
}
