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
	for range 6 {
		for _, path := range []string{"", "rdp.login ", "ssh.login ", "ssh.login rdp.login "} {
			for _, pair := range []string{"php.roster_read java.roster_export", "php.vehicle_read java.vehicle_export"} {
				play(path + "keycloak.login javascript.dashboard_open " + pair + " javascript.dashboard_close")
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
		if !v.Known || v.Shadow != shadow || !v.Unusual || v.Threshold != s.Report.Threshold || v.Probability >= v.Threshold || len(v.Expected) != 3 || v.Expected[0].Token != "javascript.dashboard_open.ok" {
			t.Fatalf("unexpected prediction %+v", v)
		}
		if shadow && (e.Risk != "low" || e.Rule != "" || e.Analysis.Score != 0 || len(warnings)+len(alarms) != 0) {
			t.Fatalf("shadow affected decision: %+v", e)
		}
		if !shadow && (e.Rule != "unusual_sequence" || len(warnings) != 1 || len(alarms) != 0) {
			t.Fatalf("rule not delivered: %+v, warnings=%d alarms=%d", e, len(warnings), len(alarms))
		}
	}
	testEvent(true)
	if err = model.Action("activate", s.Version); err != nil {
		t.Fatal(err)
	}
	testEvent(false)
	reloaded, err := localai.Open(dir)
	if err != nil || reloaded.Status().Mode != "active" {
		t.Fatalf("cannot reload active site model: %v", err)
	}
	if err = model.Action("disable", model.Status().Version); err != nil {
		t.Fatal(err)
	}
	play("ssh.login rdp.login keycloak.login java.roster_export")
	if len(warnings) != 1 || len(alarms) != 0 {
		t.Fatal("disabled model delivered a message")
	}
}
