// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package monitor

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"feuerwache.local/monitor/internal/event"
	"feuerwache.local/monitor/internal/flow"
	"feuerwache.local/monitor/internal/incidents"
	"feuerwache.local/monitor/internal/policy"
	"feuerwache.local/monitor/internal/source"
)

type webConfig struct {
	testRules
	start int
}

func (cfg *webConfig) WebStart(host, service string) int { return cfg.start }

type webFixture struct {
	m                *Monitor
	cfg              *webConfig
	log              bytes.Buffer
	alarms, messages []flow.Alert
	dir              string
}

func newWebFixture(t *testing.T, rules policy.Rules) *webFixture {
	t.Helper()
	f := &webFixture{dir: t.TempDir()}
	hosts := policy.Hosts{
		"edge": {Name: "edge", Platform: "linux", Detection: "adaptive", Collectors: []string{"nginx", "apache", "native"}},
		"sso":  {Name: "sso", Platform: "linux", Detection: "adaptive", Collectors: []string{"keycloak"}},
	}
	f.cfg = &webConfig{testRules{&fakeSettings{send: captureAlerts(&f.alarms), messenger: captureAlerts(&f.messages)}, rules}, 1}
	m, err := New(hosts, slog.New(slog.NewJSONHandler(&f.log, nil)), filepath.Join(f.dir, "receipts"), f.cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	f.m = m
	return f
}

func (f *webFixture) attach(t *testing.T) *incidents.Store {
	t.Helper()
	dir := filepath.Join(f.dir, "archive")
	db, err := incidents.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := f.m.Attach(db); err != nil {
		t.Fatal(err)
	}
	return db
}

func (f *webFixture) process(t *testing.T, host string, e event.Record) {
	t.Helper()
	if err := f.m.Process(t.Context(), host, e); err != nil {
		t.Fatal(err)
	}
}

func TestWebLogToArchiveAndDispatch(t *testing.T) {
	for _, service := range []string{"nginx", "apache"} {
		t.Run(service, func(t *testing.T) {
			f := newWebFixture(t, policy.Rules{"web_denied": {Route: "both", Threshold: 3}})
			db := f.attach(t)
			f.cfg.mode = "both"
			local := new(localCapture)
			f.m.Local = local
			var cursor, body string
			const ip = "192.0.2.123"
			poll := func() {
				t.Helper()
				var r source.RemoteLog
				_, err := r.Poll(t.Context(), "linux", service, cursor, func(ctx context.Context, cmd string) ([]byte, error) {
					if strings.Contains(cmd, "error.log") {
						return []byte("size 0\n"), nil
					}
					return []byte(fmt.Sprintf("size %d\n%s", len(body), body)), nil
				}, func(next string, e *event.Record) error {
					if e != nil {
						f.process(t, "edge", *e)
					}
					cursor = next
					return nil
				})
				if err != nil {
					t.Fatal(err)
				}
			}
			poll()
			line := "site=portal " + ip + " - secretuser [22/Dec/2026:09:10:05 +0100] \"GET /privatepath?token=secretvalue HTTP/1.1\" 403 5 \"a-referrer\" \"private-browser\"\n"
			body = strings.Repeat(line, 3)
			poll()
			if len(f.alarms) != 1 || len(f.messages) != 1 || f.alarms[0].Reason != "web_denied" || f.messages[0].Reason != "web_denied" {
				t.Fatalf("unexpected deliveries %+v %+v", f.alarms, f.messages)
			}
			page, err := db.List(t.Context(), incidents.Filter{Level: "all"})
			if err != nil || len(page.Items) != 1 {
				t.Fatalf("expected one warning, got %+v %v", page, err)
			}
			entry := page.Items[0]
			if entry.LocalAlarm != "queued" || len(local.ids) != 1 || entry.ID != local.ids[0] || local.critical[0] {
				t.Fatalf("expected one normal web notification: %+v", local)
			}
			if entry.Scope != "portal" || entry.Service != service || entry.IP != "" || entry.Account != "" || entry.Linked || entry.Alarm != "accepted" || entry.Messenger != "accepted" {
				t.Fatal(entry)
			}
			if err := db.Restore(time.Now(), func(string, time.Time, []byte) error { t.Fatal("web record in replay data"); return nil }); err != nil {
				t.Fatal(err)
			}
			if len(f.m.history) != 0 || len(f.m.paths) != 0 || len(f.m.store.View(func() policy.Hosts { return nil }).Profiles) != 0 {
				t.Fatal("web traffic entered login, sequence or learning history")
			}
			payload, _ := json.Marshal(f.alarms)
			data := cursor + f.log.String() + string(payload)
			if err := filepath.WalkDir(f.dir, func(path string, d os.DirEntry, err error) error {
				if err != nil || d.IsDir() {
					return err
				}
				raw, err := os.ReadFile(path)
				data += string(raw)
				return err
			}); err != nil {
				t.Fatal(err)
			}
			for _, private := range []string{ip, "secretuser", "privatepath", "secretvalue", "a-referrer", "private-browser"} {
				if strings.Contains(data, private) {
					t.Fatalf("web detail %q leaked to output/state", private)
				}
			}
			for _, alert := range []flow.Alert{f.alarms[0], f.messages[0]} {
				raw, _ := json.Marshal(alert.Payload())
				if bytes.Contains(raw, []byte("portal")) {
					t.Fatal("site alias in outgoing flow")
				}
			}
		})
	}
}

func TestWebCountersAndActivation(t *testing.T) {
	f := newWebFixture(t, nil)
	at := time.Now().Truncate(time.Minute)
	e := event.Record{ID: "first", Service: "nginx", Action: "web_denied", Count: 9, Time: at, IP: "192.0.2.9", Scope: "one"}
	f.process(t, "edge", e)
	f.process(t, "edge", e)
	for i, change := range []func(*event.Record){
		func(e *event.Record) { e.Service = "apache" },
		func(e *event.Record) { e.Scope = "other" },
		func(e *event.Record) { e.IP = "192.0.2.8" },
		func(e *event.Record) { e.Time = e.Time.Add(time.Minute) },
	} {
		x := e
		x.ID = fmt.Sprintf("next-%d", i)
		change(&x)
		f.process(t, "edge", x)
	}
	if len(f.messages) != 0 || len(f.alarms) != 0 || f.log.Len() != 0 {
		t.Fatal("different buckets or replay caused warning")
	}
	e.Count = 1
	e.ID = "tenth"
	f.process(t, "edge", e)
	e.ID, e.Count, e.IP = "another", 10, "192.0.2.11"
	f.process(t, "edge", e)
	if len(f.messages) != 1 || f.messages[0].Reason != "web_denied" || len(f.alarms) > 0 {
		t.Fatal("incorrect threshold or cooldown")
	}
	f.cfg.start++
	e.ID, e.Count = "fresh", 1
	f.process(t, "edge", e)
	if len(f.messages) != 1 {
		t.Fatal("inherited count on reactivation")
	}
	f.m.PruneWeb(time.Now().Add(webWindow + time.Second))
	if len(f.m.web.counts.items)+len(f.m.web.seen.items)+len(f.m.web.signals.items) != 0 || f.m.web.key != nil {
		t.Fatal("expired visitor metadata retained")
	}
}

func TestWebCorrelationUsesOnlyConfirmedLogins(t *testing.T) {
	for _, mode := range []string{"match", "other", "stale", "future", "disabled", "reactivated", "failed", "expired", "loopback"} {
		t.Run(mode, func(t *testing.T) {
			f := newWebFixture(t, nil)
			web := event.Record{ID: "w", Service: "apache", Action: "web_sensitive", Count: 1, Time: time.Now(), IP: "192.0.2.19"}
			if mode == "loopback" {
				web.IP = "127.0.0.1"
			}
			f.process(t, "edge", web)
			login := event.Record{ID: "l", Service: "keycloak", Action: "login", User: "test", Scope: "realm", Time: web.Time.Add(time.Minute), IP: web.IP, Success: true}
			switch mode {
			case "other":
				login.IP = "192.0.2.20"
			case "stale":
				login.Time = web.Time.Add(webWindow + 1)
			case "future":
				login.Time = web.Time.Add(-1)
			case "disabled":
				f.cfg.disabled = "edge/apache"
			case "reactivated":
				f.cfg.start++
			case "expired":
				f.m.PruneWeb(time.Now().Add(webWindow + time.Second))
			case "failed":
				login.Success = false
			}
			f.process(t, "sso", login)
			if len(f.alarms) != 0 || len(f.messages) == 0 || f.messages[0].Reason != "web_sensitive" {
				t.Fatal("unexpected security classification")
			}
			if mode == "match" {
				if len(f.messages) != 2 || f.messages[1].Reason != "web_before_login" {
					t.Fatal("missing web context")
				}
			} else if len(f.messages) != 1 {
				t.Fatal("unexpected correlation")
			}
		})
	}
}

func TestWebOutageIsSeparateFromFileErrors(t *testing.T) {
	f := newWebFixture(t, nil)
	db := f.attach(t)
	at := time.Now()
	f.m.SourceStatus(t.Context(), "edge", "nginx", "error", at)
	f.process(t, "edge", event.Record{ID: "log", Time: at, Service: "nginx", Action: "web_stopped", Count: 1})
	if len(f.alarms)+len(f.messages) != 0 {
		t.Fatal("source issue or shutdown message treated as outage")
	}
	tracker, cfg := availabilityFixture(t, f, "nginx")
	cfg.sample(tracker, "nginx", true, at)
	tracker.check(t.Context(), at)
	cfg.sample(tracker, "nginx", false, at.Add(time.Minute))
	tracker.check(t.Context(), at.Add(time.Minute))
	if len(f.alarms) != 0 || len(f.messages) != 1 || f.messages[0].Reason != "web_unavailable" {
		t.Fatal("wrong first stage")
	}
	cfg.sample(tracker, "nginx", false, at.Add(6*time.Minute))
	tracker.check(t.Context(), at.Add(6*time.Minute))
	cfg.sample(tracker, "nginx", true, at.Add(7*time.Minute))
	tracker.check(t.Context(), at.Add(7*time.Minute))
	p, err := db.List(t.Context(), incidents.Filter{Level: "all"})
	if err != nil || len(p.Items) != 5 || p.Items[0].Rule != "web_recovered" || p.Items[1].Risk != "critical" || len(f.alarms) != 1 || f.alarms[0].Reason != "web_escalation" {
		t.Fatalf("unexpected status handling %+v %v", p, err)
	}
}

func TestWebContextPreservesLoginAndPrivilegeAlarms(t *testing.T) {
	for _, failures := range []int{3, 10} {
		t.Run(fmt.Sprint(failures), func(t *testing.T) {
			f := newWebFixture(t, nil)
			db := f.attach(t)
			when := time.Now().UTC().Add(-time.Minute)
			const addr = "192.0.2.77"
			f.process(t, "edge", event.Record{ID: "start", Time: when, Service: "nginx", Action: "web_sensitive", Count: 1, IP: addr})
			e := event.Record{Service: "keycloak", Action: "login", Scope: "realm", IP: addr, User: "test"}
			for i := 1; i <= failures+1; i++ {
				e.ID = fmt.Sprintf("login-%d", i)
				e.Time = when.Add(time.Duration(i) * time.Second)
				e.Success = i > failures
				f.process(t, "sso", e)
			}
			p, err := db.List(t.Context(), incidents.Filter{Host: "sso"})
			if err != nil || len(p.Items) == 0 || !strings.Contains(p.Items[0].Reason, "Webanfragen") {
				t.Fatalf("missing context on login: %v %+v", err, p.Items)
			}
			if failures == 10 {
				if len(f.alarms) != 2 || f.alarms[0].Reason != "brute_force" || f.alarms[1].Reason != "possible_account_takeover" {
					t.Fatal("web context changed takeover rule")
				}
			} else if len(f.alarms) > 0 || p.Items[0].Rule != "success_after_failures" {
				t.Fatal("unexpected escalation from address alone")
			}
			e.ID, e.Time, e.Action = "grant", e.Time.Add(time.Second), "role_assign"
			f.process(t, "sso", e)
			if len(f.alarms) == 0 || f.alarms[len(f.alarms)-1].Reason != "escalation_after_failures" {
				t.Fatal("missing escalation alarm")
			}
		})
	}
}
