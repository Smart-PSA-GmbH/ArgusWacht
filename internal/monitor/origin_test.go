// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package monitor

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"feuerwache.local/monitor/internal/event"
	"feuerwache.local/monitor/internal/flow"
	"feuerwache.local/monitor/internal/incidents"
	"feuerwache.local/monitor/internal/ipcountry"
	"feuerwache.local/monitor/internal/policy"
)

func TestForeignLoginReview(t *testing.T) {
	for _, mode := range []string{"manual", "adaptive"} {
		for _, name := range []string{"host", "win"} {
			t.Run(mode+"/"+name, func(t *testing.T) {
				host := testHosts[name]
				host.Detection = mode
				host.Allow = append([]policy.Grant(nil), host.Allow...)
				host.Allow[0].Sources = nil
				hosts := policy.Hosts{name: host}
				m := archivedMonitor(t, t.TempDir(), hosts, &fakeSettings{})
				for i, ip := range []string{"::ffff:31.151.1.1", "2001:4860:7:200::1", "31.150.1.1", "10.1.1.1", "36.255.123.1"} {
					e := allowedLogin(name, i)
					e.IP, e.Time = ip, time.Now().UTC()
					emitArchived(t, m, name, e)
					item := latestRoutingEvent(t, m)
					if i < 2 {
						if item.IPCountry != "NL" || item.IPCountryCurrent || item.IPCountryEdition != ipcountry.Edition ||
							item.Rule != "foreign_ip" || item.Route != "local" || item.Risk != "medium" || item.Analysis.Score != 40 ||
							len(item.Analysis.Factors) != 2 || !strings.Contains(item.Analysis.Factors[1].Label, "(NL)") ||
							strings.Contains(item.Reason, "Lernphase") {
							t.Fatalf("unexpected review: %+v %+v", item, item.Analysis)
						}
						if len(m.store.View(func() policy.Hosts { return hosts }).Profiles) != 0 {
							t.Fatal("foreign login learned as normal")
						}
					} else if item.Rule != "" || item.Risk != "low" || item.Analysis.Score != 0 ||
						item.IPCountry != []string{"DE", "", ""}[i-2] || item.IPPublic != (i != 3) {
						t.Fatalf("wrong decision for %s: %+v", ip, item)
					}
				}
			})
		}
	}
}

func TestForeignFailuresAndEscalation(t *testing.T) {
	for _, route := range []string{"local", "messenger"} {
		t.Run(route, func(t *testing.T) {
			dir := t.TempDir()
			var alarms, warnings []flow.Alert
			cfg := testRules{&fakeSettings{send: captureAlerts(&alarms), messenger: captureAlerts(&warnings)},
				policy.Rules{"foreign_ip": {Route: route}}}
			m := archivedMonitor(t, dir, testHosts, cfg)
			start := time.Now().UTC().Add(-time.Minute)
			for i := 1; i <= 12; i++ {
				e := allowedLogin("host", i)
				e.IP, e.Success, e.Time = "31.151.1.1", i == 12, start.Add(time.Duration(i)*time.Second)
				emitArchived(t, m, "host", e)
				got := latestRoutingEvent(t, m)
				switch i {
				case 1:
					if got.Rule != "foreign_ip" || got.Analysis.Score != 41 || got.Suppressed {
						t.Fatal(got)
					}
					if err := m.archive.Close(); err != nil {
						t.Fatal(err)
					}
					m = archivedMonitor(t, dir, testHosts, cfg)
				case 2, 4, 11:
					if !got.Suppressed {
						t.Fatal("repeated warning", got)
					}
				case 3:
					if got.Rule != "repeated_login_failures" || got.Suppressed || got.Analysis.Score != 43 {
						t.Fatal(got)
					}
				case 10, 12:
					if got.Risk != "critical" || got.Analysis.Score != 100 || got.Suppressed ||
						got.Analysis.Factors[1].Points != 10 || got.IPCountry != "NL" {
						t.Fatalf("missing country contribution %+v %+v", got, got.Analysis)
					}
				}
			}
			if route == "messenger" {
				if len(warnings) != 2 || warnings[0].Reason != "foreign_ip" || strings.Contains(warnings[0].Message, "31.151.") {
					t.Fatal(warnings)
				}
				warnings = warnings[1:]
			}
			if len(warnings) != 1 || warnings[0].Reason != "repeated_login_failures" || len(alarms) != 2 ||
				alarms[0].Reason != "brute_force" || alarms[1].Reason != "possible_account_takeover" {
				t.Fatal(warnings, alarms)
			}
		})
	}
}

func TestForeignFailureCannotSuppressSuccess(t *testing.T) {
	h := testHosts["host"]
	h.Allow = []policy.Grant{{Service: "ssh", User: "ops"}}
	var messages []flow.Alert
	m := archivedMonitor(t, t.TempDir(), policy.Hosts{h.Name: h}, testRules{&fakeSettings{messenger: captureAlerts(&messages)},
		policy.Rules{"foreign_ip": {Route: "messenger"}}})
	for i := range 3 {
		e := allowedLogin("host", i)
		e.IP, e.Success = "31.151.1.1", i > 0
		emitArchived(t, m, "host", e)
	}
	if len(messages) != 2 || messages[0].Reason != "foreign_ip" || messages[1].Reason != "foreign_ip" {
		t.Fatal(messages)
	}
}

func TestForeignIPPreservesOtherRules(t *testing.T) {
	m := archivedMonitor(t, t.TempDir(), testHosts, &fakeSettings{})
	e := allowedLogin("host", 1)
	e.IP = "31.151.1.1"
	emitArchived(t, m, "host", e)
	if item := latestRoutingEvent(t, m); item.Rule != string(policy.OutsideNetwork) || item.Risk != "critical" ||
		item.Route != "alarm" || item.Analysis.Score != 90 {
		t.Fatalf("lost network policy: %+v", item)
	}
	for _, action := range []string{"ban", "unban"} {
		block := event.Record{ID: action, Time: time.Now().UTC(), IP: e.IP, Service: "fail2ban", Action: action, Success: true}
		emitArchived(t, m, "host", block)
		if got := latestRoutingEvent(t, m); got.Rule != action || got.IPCountry != "NL" || got.Analysis.Score != 30 {
			t.Fatalf("scored protection as foreign access: %+v %+v", got, got.Analysis)
		}
	}
}

func TestForeignWebFindingPreservesPrivacyAndThreshold(t *testing.T) {
	f := newWebFixture(t, policy.Rules{"web_denied": {Route: "messenger", Threshold: 2}})
	db := f.attach(t)
	e := event.Record{ID: "first", Service: "nginx", Action: "web_denied", Count: 1, Time: time.Now(), IP: "31.151.1.1"}
	f.process(t, "edge", e)
	if page, err := db.List(t.Context(), incidents.Filter{Level: "all"}); err != nil || len(page.Items) != 0 {
		t.Fatal(page, err)
	}
	e.ID = "second"
	f.process(t, "edge", e)
	item := latestRoutingEvent(t, f.m)
	if item.IP != "" || item.IPPublic || item.IPASN != 0 || item.IPPrefix != "" || item.IPNetwork != "" || item.IPCountry != "NL" ||
		item.Rule != "web_denied" || item.Analysis.Score != 40 || len(f.messages) != 1 {
		t.Fatalf("incorrect web finding %+v", item)
	}
	data, err := json.Marshal([]any{item, f.messages})
	if err != nil || strings.Contains(string(data)+f.log.String(), e.IP) {
		t.Fatal("web IP leaked", err)
	}
}
