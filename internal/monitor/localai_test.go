// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package monitor

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"feuerwache.local/monitor/internal/event"
	"feuerwache.local/monitor/internal/flow"
	"feuerwache.local/monitor/internal/incidents"
	"feuerwache.local/monitor/internal/localai"
	"feuerwache.local/monitor/internal/policy"
)

// No precomputed weights, real accounts, network transports or mocked scores.
// Fill the same archive the service trains from, then replay an independent
// ordering before and after the admin enables model-based warnings.
func TestPrivateTransformerEndToEnd(t *testing.T) {
	dir := t.TempDir()
	model, err := localai.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	store, err := incidents.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	var alarms, warnings []flow.Alert
	cfg := &fakeSettings{send: captureAlerts(&alarms), messenger: captureAlerts(&warnings)}
	h := testHosts["host"]
	h.Collectors = []string{"native", "keycloak", "json"}
	h.Applications = []string{"php", "java", "javascript"}
	h.Allow = append([]policy.Grant{}, h.Allow...)
	for _, svc := range []string{"keycloak", "php", "java", "javascript"} {
		h.Allow = append(h.Allow, policy.Grant{User: "syntheticoperator", Service: svc, Principal: "duty"})
	}
	hosts := policy.Hosts{"host": h, "win": testHosts["win"]}
	m, err := New(hosts, logger, filepath.Join(dir, "alerts"), cfg, model)
	if err != nil {
		t.Fatal(err)
	}
	if err = m.Attach(store); err != nil {
		t.Fatal(err)
	}
	when := time.Now().UTC().Add(-12 * time.Hour)
	id := 0
	play := func(sequence string) {
		t.Helper()
		when = when.Add(11 * time.Minute)
		for _, label := range strings.Fields(sequence) {
			svc, action, _ := strings.Cut(label, ".")
			id++
			when = when.Add(time.Second)
			e := event.Record{ID: fmt.Sprint(id), Time: when, User: "syntheticoperator", IP: "10.1.1.1", Service: svc, Action: action, Success: true}
			host := "host"
			if svc == "ssh" {
				e.User = "ops"
			}
			if svc == "rdp" {
				host = "win"
				e.User = "fw\\ADMIN"
			}
			if err := m.Process(t.Context(), host, e); err != nil {
				t.Fatalf("step %d %s: %v", id, label, err)
			}
		}
	}
	for range 4 {
		for i, path := range []string{"", "rdp.login ", "ssh.login rdp.login ", "ssh.login rdp.login ", "rdp.login ", ""} {
			for _, pair := range []string{"php.roster_read java.roster_export", "php.vehicle_read java.vehicle_export"} {
				row := path + "keycloak.login javascript.dashboard_open " + pair
				if i < 3 {
					row += " javascript.dashboard_close"
				} else if i == 5 {
					row = strings.TrimPrefix(row, "keycloak.login ") + " javascript.dashboard_close"
				}
				play(row)
			}
		}
	}
	rows, err := store.TrainingSessions(t.Context())
	if err != nil || len(rows) != 48 {
		t.Fatalf("got %d site sessions, err=%v alerts=%d/%d", len(rows), err, len(alarms), len(warnings))
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); model.Run(ctx, store) }()
	defer func() { cancel(); <-done }()
	deadline := time.Now().Add(20 * time.Second)
	for model.Status().Mode == "collecting" && model.Status().Error == "" && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	s := model.Status()
	if s.Mode != "shadow" || s.Report == nil || s.Report.Sessions != 48 {
		t.Fatalf("no site candidate: %+v", s)
	}
	t.Logf("site model %+v", *s.Report)
	stored, err := os.ReadFile(filepath.Join(dir, "site-model.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"duty", "syntheticoperator", "10.1.1.1", "training_key", "ADMIN"} {
		if bytes.Contains(stored, []byte(secret)) {
			t.Fatalf("private identity in model: %s", secret)
		}
	}
	testEvent := func(shadow bool) {
		t.Helper()
		play("ssh.login rdp.login keycloak.login java.roster_export")
		p, err := store.List(t.Context(), incidents.Filter{Level: "all", Limit: 1})
		if err != nil || len(p.Items) != 1 {
			t.Fatal(p, err)
		}
		e := p.Items[0]
		if e.TrainingKey != "" || e.Analysis == nil || len(e.Analysis.Models) != 1 {
			t.Fatalf("bad snapshot %+v", e)
		}
		v := e.Analysis.Models[0]
		t.Logf("score %+v risk=%s rule=%s", v, e.Risk, e.Rule)
		if v.ModelID == "" || v.ModelID != s.ModelID || !v.Known || v.Shadow != shadow || !v.Unusual || v.Threshold != s.Report.Threshold || v.Probability >= v.Threshold || len(v.Expected) != 3 || v.Expected[0].Token != "javascript.dashboard_open.ok" {
			t.Fatalf("unexpected prediction %+v", v)
		}
		if shadow && (e.Risk != "low" || e.Rule != "" || e.Analysis.Score != 0 || len(warnings)+len(alarms) != 0) {
			t.Fatalf("shadow affected decision: %+v", e)
		}
		if !shadow && (e.Rule != "unusual_sequence" || len(warnings) != 1 || len(alarms) != 0) {
			t.Fatalf("rule not delivered: %+v, warnings=%d alarms=%d", e, len(warnings), len(alarms))
		}
		label := "incident"
		if shadow {
			label = "legitimate"
		}
		if _, err := store.SetFeedback(t.Context(), e.Seq, e.ID, label, 0); err != nil {
			t.Fatal(err)
		}
	}
	testEvent(true)
	if err = model.Action("activate", s.Version); err != nil {
		t.Fatal(err)
	}
	testEvent(false)
	reloaded, err := localai.Open(dir)
	if err != nil || reloaded.Status().Mode != "active" || reloaded.Status().ModelID != s.ModelID {
		t.Fatalf("cannot reload active site model: %v", err)
	}
	comparison, err := store.CompareFeedback(t.Context())
	if err != nil || len(comparison.Site.Groups) != 2 {
		t.Fatalf("cannot compare stored judgments: %v %+v", err, comparison)
	}
	active, shadow := comparison.Site.Groups[0], comparison.Site.Groups[1]
	if active.Mode != "active" || active.ModelID != s.ModelID || active.ConfirmedHits != 1 || active.FalseHints != 0 ||
		shadow.Mode != "shadow" || shadow.ModelID != s.ModelID || shadow.ConfirmedHits != 0 || shadow.FalseHints != 1 {
		t.Fatalf("mixed feedback across modes: %+v %+v", active, shadow)
	}
	if err = model.Action("disable", model.Status().Version); err != nil {
		t.Fatal(err)
	}
	play("ssh.login rdp.login keycloak.login java.roster_export")
	if len(warnings) != 1 || len(alarms) != 0 {
		t.Fatal("disabled model delivered a message")
	}
}

type siteSessions [][]string

func (s siteSessions) TrainingSessions(context.Context) ([][]string, error) { return s, nil }

func TestSiteHintCannotDisplaceKubernetesAlarm(t *testing.T) {
	// Both resource types are known, but a login normally leads to the portal.
	var rows siteSessions
	for range 6 {
		for _, ending := range []string{" portal.close.ok", ""} {
			for _, via := range []string{"", "rdp.login.ok ", "ssh.login.ok "} {
				prefix, suffix := via+"keycloak.login.ok ", ending
				if ending == "" && via == "ssh.login.ok " {
					prefix, suffix = "", " portal.close.ok"
				}
				rows = append(rows, strings.Fields(prefix+"portal.open.ok portal.dashboard.ok kubernetes.get_pods.ok kubernetes.get_secrets.ok"+suffix),
					strings.Fields(prefix+"portal.open.ok portal.dashboard.ok kubernetes.get_pods.ok"+suffix))
			}
		}
	}
	model, err := localai.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); model.Run(ctx, rows) }()
	defer func() { cancel(); <-done }()
	for until := time.Now().Add(20 * time.Second); time.Now().Before(until) && model.Status().Mode == "collecting" && model.Status().Error == ""; {
		time.Sleep(10 * time.Millisecond)
	}
	if model.Status().Mode != "shadow" {
		t.Fatal(model.Status())
	}
	h := policy.Host{Name: "site", Platform: "linux", Detection: "adaptive", Collectors: []string{"keycloak", "kubernetes"}, Identities: []policy.Identity{
		{Service: "keycloak", Scope: "realm", User: "review", Principal: "operator"},
		{Service: "kubernetes", User: "review", Principal: "operator"},
	}}
	for _, active := range []bool{false, true} {
		if active {
			if err := model.Action("activate", model.Status().Version); err != nil {
				t.Fatal(err)
			}
		}
		var alarms, warnings []flow.Alert
		cfg := testRules{&fakeSettings{send: captureAlerts(&alarms), messenger: captureAlerts(&warnings)}, policy.Rules{"sensitive_resource": {Route: "alarm"}}}
		m := archivedMonitor(t, t.TempDir(), policy.Hosts{"site": h}, cfg)
		m.model = model
		e := event.Record{ID: "start", Time: time.Now().UTC().Add(-1 * time.Minute), Service: "keycloak", Scope: "realm", User: "review", IP: "192.0.2.1", Action: "login", Success: true}
		emitArchived(t, m, "site", e)
		e.ID, e.Time, e.Service, e.Scope, e.Action = "followup", e.Time.Add(time.Second), "kubernetes", "test/secrets/example/-", "get"
		emitArchived(t, m, "site", e)
		item := latestRoutingEvent(t, m)
		if item.Rule != "sensitive_resource" || len(alarms) != 1 || alarms[0].Reason != item.Rule || item.Alarm != "accepted" {
			t.Fatalf("lost alarm: %+v", item)
		}
		v := item.Analysis.Models[0]
		if !v.Unusual || !v.Known || v.Shadow == active || v.ModelID != model.Status().ModelID {
			t.Fatal(v)
		}
		if !active && len(warnings) != 0 || active && (len(warnings) != 1 || warnings[0].Reason != "unusual_sequence" || warnings[0].IncidentID != alarms[0].IncidentID) {
			t.Fatal(warnings)
		}
		t.Logf("mode=%s alarm=%d messenger=%d rule=%s", model.Status().Mode, len(alarms), len(warnings), item.Rule)
	}
}
