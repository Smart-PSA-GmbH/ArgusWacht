// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package monitor

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"feuerwache.local/monitor/internal/behavior"
	"feuerwache.local/monitor/internal/event"
	"feuerwache.local/monitor/internal/flow"
	"feuerwache.local/monitor/internal/incidents"
	"feuerwache.local/monitor/internal/policy"
)

func archivedMonitor(t *testing.T, dir string, hosts policy.Hosts, cfg Settings) *Monitor {
	t.Helper()
	profiles, err := behavior.Open(filepath.Join(dir, "behavior.json"))
	if err != nil {
		t.Fatal(err)
	}
	m, err := NewWithBehavior(hosts, logger, filepath.Join(dir, "alerts"), cfg, nil, profiles, nil)
	if err != nil {
		t.Fatal(err)
	}
	s, err := incidents.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	if err := s.Receipts(m.dir, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := m.Attach(s); err != nil {
		t.Fatal(err)
	}
	return m
}

func emitArchived(t *testing.T, m *Monitor, host string, e event.Record) {
	t.Helper()
	if err := m.Process(t.Context(), host, e); err != nil {
		t.Fatal(err)
	}
}

func TestRestartAcrossBruteForceAndTakeover(t *testing.T) {
	for _, name := range []string{"host", "win"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			var alarms, warnings []flow.Alert
			cfg := &fakeSettings{send: captureAlerts(&alarms), messenger: captureAlerts(&warnings)}
			m := archivedMonitor(t, dir, testHosts, cfg)
			now := time.Now().UTC().Add(-time.Minute)
			for i := 1; i <= 11; i++ {
				e := allowedLogin(name, i)
				e.Time = now.Add(time.Duration(i) * time.Second)
				e.Success = i == 11
				emitArchived(t, m, name, e)
				if i == 9 || i == 10 {
					if err := m.archive.Close(); err != nil {
						t.Fatal(err)
					}
					m = archivedMonitor(t, dir, testHosts, cfg)
					emitArchived(t, m, name, e)
				}
				if len(alarms) != max(0, i-9) {
					t.Fatalf("after %d events got %d alarms", i, len(alarms))
				}
			}
			if len(warnings) != 1 || warnings[0].Reason != "repeated_login_failures" || alarms[0].Reason != "brute_force" || alarms[1].Reason != "possible_account_takeover" {
				t.Fatalf("alarms %+v warnings %+v", alarms, warnings)
			}
			p, err := m.archive.List(t.Context(), incidents.Filter{Level: "all"})
			if err != nil || p.Pending != 0 || len(p.Items) != 11 || p.Items[0].Alarm != "accepted" || p.Items[1].Alarm != "accepted" || p.Items[8].Messenger != "accepted" || !p.Items[2].Suppressed {
				t.Fatalf("%v: %+v", err, p)
			}
		})
	}
}

func TestRestartCannotTransferExpiredOrReplacedLogins(t *testing.T) {
	for _, replace := range []bool{false, true} {
		dir := t.TempDir()
		hosts := policy.Hosts{"host": testHosts["host"]}
		var alarms []flow.Alert
		cfg := &fakeSettings{send: captureAlerts(&alarms)}
		m := archivedMonitor(t, dir, hosts, cfg)
		for i := range 9 {
			e := allowedLogin("host", i)
			e.Success = false
			emitArchived(t, m, "host", e)
		}
		m.archive.Close()
		last := allowedLogin("host", 10)
		last.Success = false
		if replace {
			h := hosts["host"]
			h.Instance++
			hosts["host"] = h
		} else {
			last.Time = last.Time.Add(11 * time.Minute)
		}
		m = archivedMonitor(t, dir, hosts, cfg)
		emitArchived(t, m, "host", last)
		if len(alarms) > 0 {
			t.Fatal("unrelated attempts raised an alarm")
		}
	}
}

func TestConfirmedIdentityAcrossServicesAndRestart(t *testing.T) {
	for _, change := range []bool{false, true} {
		t.Run(fmt.Sprintf("changed=%t", change), func(t *testing.T) {
			dir := t.TempDir()
			hosts := policy.Hosts{
				"win": {Name: "win", Platform: "windows", Detection: "adaptive", Collectors: []string{"native"}, Identities: []policy.Identity{{Service: "rdp", User: "FW\\admin", Principal: "desk"}}},
				"idp": {Name: "idp", Platform: "linux", Detection: "adaptive", Collectors: []string{"keycloak"}, Identities: []policy.Identity{{Service: "keycloak", Scope: "realm", User: "person-45", Principal: "desk"}}},
			}
			var alarms []flow.Alert
			cfg := &fakeSettings{send: captureAlerts(&alarms)}
			m := archivedMonitor(t, dir, hosts, cfg)
			for i := range 4 {
				e := allowedLogin("win", i)
				e.Success = i == 3
				emitArchived(t, m, "win", e)
			}
			m.archive.Close()
			if change {
				hosts["win"].Identities[0].Principal = "other"
			}
			m = archivedMonitor(t, dir, hosts, cfg)
			e := allowedLogin("win", 5)
			e.Service, e.Action, e.User, e.Scope = "keycloak", "role_assign", "person-45", "realm"
			emitArchived(t, m, "idp", e)
			if change && len(alarms) != 0 || !change && (len(alarms) != 1 || alarms[0].Reason != "escalation_after_failures") {
				t.Fatalf("alarms %+v", alarms)
			}
			if !change {
				p, err := m.archive.List(t.Context(), incidents.Filter{Level: "all", RelatedTo: 5})
				if err != nil || len(p.Items) != 5 || !p.Items[0].Linked || p.Items[0].Host != "idp" || p.Items[1].Host != "win" {
					t.Fatalf("incomplete linked history: %v, %+v", err, p)
				}
			}
		})
	}
}

func TestRestartDoesNotLearnOrResendPending(t *testing.T) {
	dir := t.TempDir()
	calls := 0
	cfg := testRules{&fakeSettings{
		send:      func(context.Context, flow.Alert) error { calls++; return errors.New("unknown outcome") },
		messenger: func(context.Context, flow.Alert) error { calls++; return nil },
	}, policy.Rules{"source_unavailable": {Route: "both"}}}
	h := testHosts["host"]
	h.Detection = "adaptive"
	hosts := policy.Hosts{"host": h}
	current := func() policy.Hosts { return hosts }
	m := archivedMonitor(t, dir, hosts, cfg)
	e := allowedLogin("host", 9)
	e.Time = time.Now().UTC().Add(-time.Minute)
	emitArchived(t, m, "host", e)
	m.SourceStatus(t.Context(), "host", "native", "error", time.Now())
	if err := m.store.Flush(current); err != nil {
		t.Fatal(err)
	}
	m.archive.Close()
	m = archivedMonitor(t, dir, hosts, cfg)
	emitArchived(t, m, "host", e)
	v := m.store.View(current)
	if len(v.Profiles) != 1 || v.Profiles[0].Count != 1 {
		t.Fatalf("learned twice or lost profile: %+v", v)
	}
	p, err := m.archive.List(t.Context(), incidents.Filter{Level: "pending"})
	if err != nil || p.Pending != 1 || len(p.Items) != 1 || p.Items[0].Alarm != "pending" || p.Items[0].Messenger != "accepted" || calls != 2 {
		t.Fatalf("calls=%d, page=%+v err=%v", calls, p, err)
	}
}

func TestArchiveWriteFailureIsSafeToRetry(t *testing.T) {
	dir := t.TempDir()
	h := testHosts["win"]
	h.Detection = "adaptive"
	hosts := policy.Hosts{"win": h}
	m := archivedMonitor(t, dir, hosts, &fakeSettings{})
	db, err := sql.Open("sqlite", filepath.Join(dir, "incidents.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("CREATE TRIGGER reject_insert BEFORE INSERT ON events BEGIN SELECT RAISE(FAIL,'test write failure'); END"); err != nil {
		t.Fatal(err)
	}
	e := allowedLogin("win", 1)
	e.Time = time.Now().UTC()
	e.Device = "test-station"
	if err := m.Process(t.Context(), "win", e); err == nil {
		t.Fatal("collector was allowed to advance past a failed write")
	}
	current := func() policy.Hosts { return hosts }
	if got := m.store.View(current); len(got.Profiles) != 0 {
		t.Fatal("uncommitted event affected learning")
	}
	if _, err := db.Exec("DROP TRIGGER reject_insert"); err != nil {
		t.Fatal(err)
	}
	emitArchived(t, m, "win", e)
	emitArchived(t, m, "win", e)
	v := m.store.View(current)
	if len(m.history["win"]) != 1 || len(v.Profiles) != 1 || v.Profiles[0].Count != 1 || v.Profiles[0].Device != e.Device {
		t.Fatalf("retry was lost or counted twice: %+v", v)
	}
}

func TestRestartWithSudoAndProtection(t *testing.T) {
	dir := t.TempDir()
	h := testHosts["host"]
	h.Detection = "adaptive"
	hosts := policy.Hosts{"host": h}
	var warnings []flow.Alert
	cfg := &fakeSettings{messenger: captureAlerts(&warnings)}
	m := archivedMonitor(t, dir, hosts, cfg)
	login := allowedLogin("host", 1)
	login.Session = "0123456789abcdef0123456789abcdef:a:3"
	emitArchived(t, m, "host", login)
	sudo := login
	sudo.ID, sudo.Action, sudo.IP, sudo.Success, sudo.SudoFailures = "sudo1", "sudo_failure", "", false, 2
	sudo.Time = login.Time.Add(time.Second)
	emitArchived(t, m, "host", sudo)
	ban := event.Record{ID: "ban1", Service: "fail2ban", Action: "ban", IP: login.IP, Time: sudo.Time, Success: true}
	emitArchived(t, m, "host", ban)
	m.archive.Close()
	m = archivedMonitor(t, dir, hosts, cfg)
	sudo.ID, sudo.Time, sudo.SudoFailures = "sudo2", login.Time.Add(2*time.Second), 1
	emitArchived(t, m, "host", sudo)
	p, err := m.archive.List(t.Context(), incidents.Filter{Level: "all", RelatedTo: 4})
	if err != nil || len(p.Items) != 3 || p.Items[0].Rule != "sudo_failures" || p.Items[2].Action != "login" {
		t.Fatalf("sudo history %+v, %v", p, err)
	}
	emitArchived(t, m, "host", allowedLogin("host", 5))
	if len(warnings) != 2 || warnings[0].Reason != "sudo_failures" || warnings[1].Reason != "access_after_ban" {
		t.Fatalf("warnings %+v", warnings)
	}
}

func TestArchiveRestoresModelContextWithoutScoring(t *testing.T) {
	dir := t.TempDir()
	var warnings []flow.Alert
	cfg := &fakeSettings{messenger: captureAlerts(&warnings)}
	start := func(model Scorer) *Monitor {
		m, err := New(testHosts, logger, filepath.Join(dir, "alerts"), cfg, model)
		if err != nil {
			t.Fatal(err)
		}
		s, err := incidents.Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.Close() })
		if err := m.Attach(s); err != nil {
			t.Fatal(err)
		}
		return m
	}
	m := start(new(longContextScorer))
	for i, name := range []string{"host", "win", "host", "win"} {
		emitArchived(t, m, name, allowedLogin(name, i+1))
	}
	m.archive.Close()
	scorer := new(longContextScorer)
	m = start(scorer)
	if len(scorer.history) != 0 || len(warnings) != 0 {
		t.Fatal("restore repeated a model evaluation")
	}
	emitArchived(t, m, "host", allowedLogin("host", 5))
	if !slices.Equal(scorer.history, []string{"ssh.login.ok", "rdp.login.ok", "ssh.login.ok", "rdp.login.ok"}) || len(warnings) != 1 || warnings[0].Reason != "unusual_sequence" {
		t.Fatalf("history %v, warnings %+v", scorer.history, warnings)
	}
}
