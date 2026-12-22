// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package monitor

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"feuerwache.local/monitor/internal/behavior"
	"feuerwache.local/monitor/internal/event"
	"feuerwache.local/monitor/internal/flow"
	"feuerwache.local/monitor/internal/policy"
)

type accounts map[string]string

func (d accounts) Lookup(_, _, _, user string) (string, string) {
	if value := d[user]; value == "disabled" {
		return value, ""
	} else if value != "" {
		return "active", value
	}
	return "", ""
}

func TestAdaptiveReviewAndCriticalChain(t *testing.T) {
	h := policy.Host{Name: "idp", Platform: "linux", Detection: "adaptive", Collectors: []string{"keycloak"}, Allow: []policy.Grant{
		{Service: "keycloak", Action: "login", Scope: "private-realm", User: "private-login", Principal: "duty"},
	}}
	hosts := policy.Hosts{h.Name: h}
	var alarms, warnings []flow.Alert
	cfg := &fakeSettings{send: captureAlerts(&alarms), messenger: captureAlerts(&warnings)}
	dir := t.TempDir()
	store, _ := behavior.Open("")
	start := func() *Monitor {
		m, err := NewWithBehavior(hosts, logger, dir, cfg, nil, store, nil)
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	m := start()
	now := time.Now().UTC().Add(-30 * time.Second)
	e := event.Record{Service: "keycloak", Action: "login", User: "private-login", Scope: "private-realm", IP: "192.0.2.1"}
	emit := func(i int) {
		t.Helper()
		e.ID = fmt.Sprintf("private-%d", i)
		e.Time = now.Add(time.Duration(i) * time.Second)
		if err := m.Process(context.Background(), h.Name, e); err != nil {
			t.Fatal(err)
		}
	}
	for i := range 3 {
		emit(i)
		emit(i)
	}
	e.Success = true
	emit(3)
	e.Action = "role_assign"
	emit(4)
	emit(5)
	if len(warnings) != 2 || len(alarms) != 1 || alarms[0].Reason != "escalation_after_failures" || alarms[0].Type != "IT-Sicherheitsalarm" {
		t.Fatalf("alarms %+v warnings %+v", alarms, warnings)
	}
	checkWarning(t, warnings[0], "repeated_login_failures")
	checkWarning(t, warnings[1], "success_after_failures")
	if payload, _ := json.Marshal(alarms[0].Payload()); strings.Contains(string(payload), "private-") || strings.Contains(string(payload), e.IP) {
		t.Fatal("private metadata sent")
	}
	if v := store.View(func() policy.Hosts { return hosts }); len(v.Profiles) != 0 {
		t.Fatal("learned suspicious login", v)
	}
	m = start()
	emit(4)
	if len(warnings) != 2 {
		t.Fatal("replayed critical event downgraded after restart")
	}
}

func TestAdaptiveDirectoryAndIndependentSources(t *testing.T) {
	for _, linked := range []bool{false, true} {
		h := policy.Host{Platform: "linux", Detection: "adaptive", Collectors: []string{"native", "kubernetes"}}
		hosts := policy.Hosts{}
		for _, name := range []string{"a", "b", "cluster"} {
			h.Name = name
			hosts[name] = h
		}
		lookup := accounts{"blocked": "disabled"}
		if linked {
			lookup["ops"] = "person-1"
			lookup["admin-02"] = "person-1"
		}
		var alarms, warnings []flow.Alert
		cfg := &fakeSettings{send: captureAlerts(&alarms), messenger: captureAlerts(&warnings)}
		s, _ := behavior.Open("")
		m, err := NewWithBehavior(hosts, logger, t.TempDir(), cfg, nil, s, lookup)
		if err != nil {
			t.Fatal(err)
		}
		e := example(1)
		e.Time = time.Now().Add(-time.Minute)
		emit := func(host string) {
			t.Helper()
			e.Time = e.Time.Add(time.Second)
			if err := m.Process(context.Background(), host, e); err != nil {
				t.Fatal(err)
			}
		}
		emit("a")
		emit("a")
		emit("b")
		if len(warnings)+len(alarms) > 0 || s.View(func() policy.Hosts { return hosts }).Profiles[0].Count != 1 {
			t.Fatal("ordinary or duplicate login was mishandled")
		}
		e.Service, e.User, e.Action, e.Scope = "kubernetes", "admin-02", "get", "private/secrets/hidden/-"
		emit("cluster")
		if linked {
			if len(alarms) != 1 || len(warnings) != 0 || alarms[0].Reason != "lateral_secrets" {
				t.Fatal("missing correlation", alarms, warnings)
			}
		} else if len(alarms) != 0 || len(warnings) != 1 || warnings[0].Reason != "shared_source_secrets" {
			t.Fatal("shared NAT treated as one actor", alarms, warnings)
		}
		e = example(2)
		e.Time = time.Now()
		e.User = "blocked"
		emit("a")
		if warnings[len(warnings)-1].Reason != "disabled_account" {
			t.Fatal("missing disabled account warning")
		}
	}
}

func TestAdaptiveWorkloadsAndReuse(t *testing.T) {
	hosts := workloadHosts(t, `{"service":"ssh","user":"ops","sources":["10.0.0.0/8"]}`)
	h := hosts["node"]
	h.Detection = "adaptive"
	h.Instance = 2
	hosts[h.Name] = h
	var alarms, warnings []flow.Alert
	cfg := &fakeSettings{send: captureAlerts(&alarms), messenger: captureAlerts(&warnings)}
	m, err := New(hosts, logger, t.TempDir(), cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	emit := func(e event.Record) {
		t.Helper()
		e.Time = time.Now().UTC()
		if err := m.Process(context.Background(), "node", e); err != nil {
			t.Fatal(err)
		}
	}
	emit(example(1))
	e := event.Record{ID: "02", Service: "mqtt", Action: "subscribe", User: "display", Scope: "station/+", IP: "10.1.1.3", ClientID: "screen", Success: true}
	emit(e)
	e.ID, e.Action, e.Scope, e.Observed, e.Success = "03", "publish", "station/a", true, false
	emit(e)
	emit(event.Record{ID: "04", Service: "docker", Action: "exec_start", Scope: "station", Success: true})
	if len(alarms) != 1 || alarms[0].Reason != string(policy.OutsideNetwork) || len(warnings) != 3 || warnings[0].Reason != "mqtt_wildcard" || warnings[1].Reason != string(policy.ObservedDenied) || warnings[2].Reason != "container_review" {
		t.Fatal(alarms, warnings)
	}
	for i := range 3 {
		x := example(30 + i)
		x.User, x.Success = "worker", false
		emit(x)
	}
	h.Instance++
	hosts["node"] = h
	e = example(34)
	e.User = "worker"
	emit(e)
	emit(example(1))
	if len(warnings) != 4 || warnings[3].Reason != "repeated_login_failures" || len(alarms) != 2 || alarms[0].IncidentID == alarms[1].IncidentID {
		t.Fatal("replacement inherited incident or history")
	}
}
