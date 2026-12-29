// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package monitor

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"feuerwache.local/monitor/internal/event"
	"feuerwache.local/monitor/internal/flow"
	"feuerwache.local/monitor/internal/incidents"
	"feuerwache.local/monitor/internal/policy"
)

type patternSettings struct {
	testRules
}

func (s patternSettings) NotificationDelivery() (func(context.Context, flow.Alert) error, func(context.Context, flow.Alert) error, time.Duration, string, int) {
	a, b, _, mode, rev := s.testRules.NotificationDelivery()
	return a, b, time.Second, mode, rev
}

func TestRecurringWarningsAcrossPlatforms(t *testing.T) {
	for _, platform := range []string{"linux", "windows"} {
		t.Run(platform, func(t *testing.T) {
			dir := t.TempDir()
			h := policy.Host{Name: "gateway", Platform: platform, Collectors: []string{"docker", "mqtt"}, Detection: "adaptive", Instance: 2}
			hosts := policy.Hosts{h.Name: h}
			var warnings, alarms []flow.Alert
			settings := patternSettings{testRules{&fakeSettings{messenger: captureAlerts(&warnings), send: captureAlerts(&alarms)}, policy.Rules{}}}
			m := archivedMonitor(t, dir, hosts, settings)
			base := time.Now().UTC().Add(-time.Hour)
			index := 0
			emit := func(seconds int, service, action, scope string) incidents.Event {
				t.Helper()
				index++
				record := event.Record{ID: fmt.Sprint(index), Service: service, Action: action, Scope: scope, Time: base.Add(time.Duration(seconds) * time.Second), Success: true}
				if service == "mqtt" {
					record.ClientID, record.User = "private-client", "private-user"
				}
				emitArchived(t, m, h.Name, record)
				page, err := m.archive.List(t.Context(), incidents.Filter{Level: "all", Limit: 1})
				if err != nil || len(page.Items) != 1 || page.Pending != 0 {
					t.Fatalf("invalid archive %v %v", page, err)
				}
				return page.Items[0]
			}
			const scope = "private-portal-1"
			cycle := func(seconds int) incidents.Event {
				t.Helper()
				create := emit(seconds, "docker", "exec_create", scope)
				start := emit(seconds, "docker", "exec_start", scope)
				if start.Pattern == nil || create.Pattern == nil || start.Pattern.ID != create.Pattern.ID || start.Pattern.Reason != "pair" || !start.Suppressed || start.Messenger != "" {
					t.Fatalf("pair not recognized: create=%+v start=%+v", create.Pattern, start.Pattern)
				}
				return create
			}
			first := cycle(0)
			cycle(300)
			cycle(600)
			cycle(900)
			cycle(1200)
			repeat := cycle(1500)
			if repeat.Suppressed || repeat.Pattern.IntervalSeconds != 300 || repeat.Pattern.Count != 11 || len(warnings) != 4 ||
				!strings.Contains(warnings[3].Message, "Ereignisse") || strings.Contains(warnings[3].Message, scope) {
				t.Fatalf("reminder at 15 min %+v %v", repeat.Pattern, warnings)
			}
			if _, err := m.archive.SetFeedback(t.Context(), first.Seq, first.ID, "false_positive", 0); err != nil {
				t.Fatal(err)
			}
			if err := m.archive.Close(); err != nil {
				t.Fatal(err)
			}
			m = archivedMonitor(t, dir, hosts, settings)
			var logs bytes.Buffer
			m.log = slog.New(slog.NewJSONHandler(&logs, nil))
			for _, sec := range []int{1800, 2100, 2400, 2700} {
				got := cycle(sec)
				if got.Pattern.Reason != "false_positive" || !got.Suppressed || got.Messenger != "" || got.Alarm != "" || got.Risk != "medium" || got.Route != "messenger" || len(warnings) != 4 {
					t.Fatalf("lost review after restart %+v %+v", got, got.Pattern)
				}
			}
			if logs.Len() != 0 {
				t.Fatalf("bundled false positives filled the operational log: %s", logs.String())
			}
			if _, err := m.archive.SetFeedback(t.Context(), first.Seq, first.ID, "incident", 1); err != nil {
				t.Fatal(err)
			}
			extra := emit(3000, "docker", "exec_create", scope)
			if extra.Suppressed || len(warnings) != 5 || !bytes.Contains(logs.Bytes(), []byte(extra.ID)) {
				t.Fatal("confirmed incident was bundled")
			}
			if _, err := m.archive.SetFeedback(t.Context(), first.Seq, first.ID, "false_positive", 2); err != nil {
				t.Fatal(err)
			}
			other := emit(3300, "docker", "exec_create", "private-other")
			changed := emit(3310, "docker", "exec_create", scope)
			if other.Suppressed || changed.Suppressed || len(warnings) != 7 {
				t.Fatal("scope or cadence change was bundled")
			}
			// A second, unrelated service learns its own cadence, with an account.
			for i := range 5 {
				got := emit(2750+30*i, "mqtt", "subscribe", "private/#")
				if got.Suppressed != (i >= 3) || got.Pattern == nil || (i >= 3 && got.Pattern.Reason != "recurring") {
					t.Fatalf("non-Docker recurrence %d: %+v %+v", i, got, got.Pattern)
				}
			}
			settings.revision++
			if got := emit(2900, "mqtt", "subscribe", "private/#"); got.Suppressed || got.Pattern.Count != 1 {
				t.Fatal("changed delivery settings inherited pattern")
			}
			for i := 1; i < 4; i++ {
				emit(2900+30*i, "mqtt", "subscribe", "private/#")
			}
			h.Instance++
			hosts[h.Name] = h
			if got := emit(3020, "mqtt", "subscribe", "private/#"); got.Suppressed || got.Pattern.Count != 1 {
				t.Fatal("new host generation inherited pattern")
			}
			settings.rules["container_review"] = policy.RuleSetting{Route: "both"}
			for i := range 5 {
				got := emit(2950+30*i, "docker", "exec_create", scope)
				if got.Suppressed || got.Alarm != "accepted" || got.Messenger != "accepted" {
					t.Fatal("protected alarm route was bundled")
				}
			}
			if len(alarms) != 5 {
				t.Fatalf("lost alarms: %d", len(alarms))
			}
		})
	}
}

func TestDockerPairWithCooldownAndFailure(t *testing.T) {
	for _, succeed := range []bool{false, true} {
		h := policy.Host{Name: "gateway", Platform: "linux", Detection: "adaptive", Collectors: []string{"docker"}}
		calls := 0
		cfg := &fakeSettings{messenger: func(context.Context, flow.Alert) error {
			calls++
			if !succeed {
				return fmt.Errorf("no confirmation")
			}
			return nil
		}}
		m := archivedMonitor(t, t.TempDir(), policy.Hosts{h.Name: h}, cfg)
		var logs bytes.Buffer
		m.log = slog.New(slog.NewJSONHandler(&logs, nil))
		now := time.Now().UTC().Add(-20 * time.Minute)
		for i := range 23 {
			for j, action := range []string{"exec_create", "exec_start", "exec_die"} {
				e := event.Record{ID: fmt.Sprintf("%d-%d", i, j), Service: "docker", Action: action, Scope: "portal", Success: true, Time: now.Add(time.Duration(i*30)*time.Second + time.Duration(j)*time.Millisecond)}
				emitArchived(t, m, h.Name, e)
			}
		}
		page, err := m.archive.List(t.Context(), incidents.Filter{Level: "all", Limit: 100})
		if err != nil || len(page.Items) != 69 {
			t.Fatalf("missing archive: %d %v", len(page.Items), err)
		}
		if succeed && (calls != 1 || page.Pending != 0) {
			t.Fatalf("extra requests for an accepted pattern: %d, pending %d", calls, page.Pending)
		}
		if !succeed && (calls != 6 || page.Pending != calls) {
			t.Fatalf("unconfirmed deliveries changed: %d, pending %d", calls, page.Pending)
		}
		if succeed {
			compact, err := m.archive.List(t.Context(), incidents.Filter{Compact: true})
			if err != nil || len(compact.Items) != 1 || compact.Items[0].Repetitions == nil ||
				compact.Items[0].Repetitions.Count != 45 || compact.Items[0].Messenger != "accepted" {
				t.Fatalf("expected one warning with 45 repeats, got %d rows: %v", len(compact.Items), err)
			}
		}
		// During warm-up two creates are still ordinary cooldowns. All
		// later cycles and paired starts have a confirmed predecessor.
		want := 3
		if !succeed {
			want = 46
			if bytes.Count(logs.Bytes(), []byte(`"level":"ERROR"`)) != calls {
				t.Fatal("delivery errors hidden")
			}
		}
		if bytes.Count(logs.Bytes(), []byte(`"risk":"medium"`)) != want ||
			bytes.Count(logs.Bytes(), []byte(`"action":"exec_die"`)) != 1 {
			t.Fatalf("unexpected operational log for success=%t:\n%s", succeed, logs.String())
		}
	}
}

func TestRoutineExitLogRequiresArchiveAndSameContainer(t *testing.T) {
	h := policy.Host{Name: "edge", Platform: "windows", Collectors: []string{"docker"}, Detection: "adaptive"}
	hosts := policy.Hosts{h.Name: h}
	cfg := &fakeSettings{}
	m := archivedMonitor(t, t.TempDir(), hosts, cfg)
	var logs bytes.Buffer
	m.log = slog.New(slog.NewJSONHandler(&logs, nil))
	base := time.Now().UTC().Add(-time.Hour)
	i := 0
	emit := func(minutes int, scope, action string) {
		t.Helper()
		i++
		emitArchived(t, m, h.Name, event.Record{ID: fmt.Sprint(i), Service: "docker", Action: action,
			Scope: scope, Success: true, Time: base.Add(time.Duration(minutes) * time.Minute)})
	}
	emit(0, "portal", "exec_die")
	emit(1, "api", "exec_die")
	emit(14, "portal", "exec_die")
	emit(15, "portal", "exec_die")
	emit(16, "portal", "die")
	emit(16, "portal", "die")
	h.Instance++
	hosts[h.Name] = h
	emit(17, "portal", "exec_die")
	emit(18, "portal", "exec_die")
	page, err := m.archive.List(t.Context(), incidents.Filter{Level: "all"})
	if err != nil || len(page.Items) != 8 || bytes.Count(logs.Bytes(), []byte(`"action":"exec_die"`)) != 4 ||
		bytes.Count(logs.Bytes(), []byte(`"action":"die"`)) != 2 {
		t.Fatalf("unexpected exit logs for %d archive rows: %v\n%s", len(page.Items), err, logs.String())
	}
	logs.Reset()
	m, err = New(hosts, m.log, "", cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	emit(19, "portal", "exec_die")
	emit(20, "portal", "exec_die")
	if bytes.Count(logs.Bytes(), []byte(`"action":"exec_die"`)) != 2 {
		t.Fatal("lost exit without archive")
	}
}

func TestWebPatternDescribesSiteWithoutChangingDelivery(t *testing.T) {
	f := newWebFixture(t, nil)
	db := f.attach(t)
	h, _ := f.m.hosts.Host("edge")
	at := time.Now().UTC().Truncate(time.Minute)
	for i := range 5 {
		id := fmt.Sprint(i)
		rec := event.Record{ID: id, Service: "nginx", Action: "web_denied", Count: 3, Scope: "portal",
			Time: at.Add(time.Duration(i) * time.Minute), IP: fmt.Sprintf("192.0.2.%d", i+1)}
		d, err := f.m.recordWeb(h, rec, id, policy.RuleSetting{Threshold: 3, Route: "messenger"}, 0, false, true)
		if err != nil || !d.warning || d.repeated {
			t.Fatalf("web threshold changed: %+v %v", d, err)
		}
		if err := db.Accepted(id, false); err != nil {
			t.Fatal(err)
		}
	}
	page, err := db.List(t.Context(), incidents.Filter{Level: "all", Limit: 5})
	if err != nil || len(page.Items) != 5 {
		t.Fatalf("web archive: %+v %v", page, err)
	}
	last := page.Items[0]
	if last.Pattern == nil || last.Pattern.Count != 5 || last.Pattern.Reason != "" || last.IP != "" || last.Suppressed {
		t.Fatalf("unexpected web pattern %+v", last)
	}
}
