// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package monitor

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"feuerwache.local/monitor/internal/control"
	"feuerwache.local/monitor/internal/flow"
	"feuerwache.local/monitor/internal/incidents"
	"feuerwache.local/monitor/internal/policy"
	"feuerwache.local/monitor/internal/provider"
)

type localCapture struct {
	ids      []string
	rules    []string
	critical []bool
}

func (s *localCapture) Enqueue(id, host, service, rule string, critical bool) (string, error) {
	s.ids = append(s.ids, id)
	s.rules = append(s.rules, rule)
	s.critical = append(s.critical, critical)
	return "queued", nil
}

func TestNotificationModesAndEscalation(t *testing.T) {
	for _, test := range []struct {
		name, mode string
		httpErr    error
		wantHTTP   int
		notify     bool
	}{
		{"app alone", "app", nil, 0, true},
		{"accepted", "fallback", nil, 2, false},
		{"timeout", "fallback", context.DeadlineExceeded, 2, true},
		{"rejected", "fallback", flow.Rejected(503), 2, true},
		{"parallel", "both", nil, 2, true},
		{"parallel rejected", "both", flow.Rejected(503), 2, true},
		{"external only", "groupalarm", context.DeadlineExceeded, 2, false},
	} {
		for _, detection := range []string{"manual", "adaptive"} {
			t.Run(test.name+"/"+detection, func(t *testing.T) {
				h := testHosts["host"]
				h.Detection = detection
				local := new(localCapture)
				var sent []flow.Alert
				send := func(_ context.Context, a flow.Alert) error {
					if test.mode == "both" && len(local.ids) != len(sent)+1 {
						t.Fatal("parallel delivery waited for HTTP")
					}
					sent = append(sent, a)
					return test.httpErr
				}
				cfg := &fakeSettings{mode: test.mode}
				if test.mode != "app" {
					cfg.send, cfg.messenger = send, send
				}
				m := archivedMonitor(t, t.TempDir(), policy.Hosts{h.Name: h}, cfg)
				m.Local = local
				now := time.Now().UTC()
				for n := 1; n <= 10; n++ {
					e := allowedLogin(h.Name, n)
					e.Success = false
					e.Time = now.Add(time.Duration(n-12) * time.Second)
					emitArchived(t, m, h.Name, e)
					emitArchived(t, m, h.Name, e)
				}
				if len(sent) != test.wantHTTP || (len(sent) > 0 && (sent[0].Type != flow.WarningType || sent[1].Type == flow.WarningType)) {
					t.Fatalf("wrong HTTP delivery: %+v", sent)
				}
				if test.notify {
					if !slices.Equal(local.rules, []string{"repeated_login_failures", "brute_force"}) || !slices.Equal(local.critical, []bool{false, true}) {
						t.Fatalf("wrong app delivery: %+v", local)
					}
				} else if len(local.ids) != 0 {
					t.Fatalf("unexpected app delivery: %+v", local)
				}
				page, err := m.archive.List(t.Context(), incidents.Filter{})
				if err != nil {
					t.Fatal(err)
				}
				var queued int
				for _, item := range page.Items {
					if item.LocalAlarm == "queued" {
						queued++
						if !slices.Contains(local.ids, item.ID) || item.Suppressed {
							t.Fatalf("unrelated alert: %+v", item)
						}
					}
				}
				if queued != len(local.ids) {
					t.Fatalf("archived %d local notifications, want %d", queued, len(local.ids))
				}
			})
		}
	}
}

func TestPartialFlowsAndQuietRules(t *testing.T) {
	for _, test := range []struct {
		route, mode   string
		app, external int
	}{
		{"local", "both", 0, 0},
		{"both", "fallback", 1, 1},
		{"messenger", "fallback", 1, 0},
		{"messenger", "groupalarm", 0, 0},
		{"alarm", "fallback", 0, 1},
		{"both", "both", 1, 1},
	} {
		t.Run(test.route+"/"+test.mode, func(t *testing.T) {
			var sent []flow.Alert
			cfg := testRules{&fakeSettings{mode: test.mode, send: captureAlerts(&sent)}, policy.Rules{"source_unavailable": {Route: test.route}}}
			m := archivedMonitor(t, t.TempDir(), testHosts, cfg)
			local := new(localCapture)
			m.Local = local
			at := time.Now()
			for range 2 {
				m.SourceStatus(t.Context(), "host", "native", "offline", at)
			}
			if len(local.ids) != test.app || len(sent) != test.external || len(local.critical) > 0 && local.critical[0] {
				t.Fatalf("app %+v, external %+v", local, sent)
			}
		})
	}
}

func TestEscalationFallbackIndependentOfMessenger(t *testing.T) {
	f := newWebFixture(t, policy.Rules{"server_unavailable": {Threshold: 90, Route: "both"}, "server_escalation": {Threshold: 5, Route: "both"}})
	f.attach(t)
	fail := func(context.Context, flow.Alert) error { return flow.Rejected(500) }
	f.cfg.send, f.cfg.messenger = fail, fail
	fallback := &localCapture{}
	f.m.Local = fallback
	o, _ := availabilityFixture(t, f)
	at := time.Now().UTC()
	for _, s := range []int{0, 90, 389, 390, 400, 700} {
		o.check(t.Context(), at.Add(time.Duration(s)*time.Second))
	}
	if !slices.Equal(fallback.rules, []string{"server_unavailable", "server_escalation"}) || !slices.Equal(fallback.critical, []bool{false, true}) {
		t.Fatal("wrong fallback sequence", fallback)
	}
}

type unavailableLocal struct{}

func (unavailableLocal) Enqueue(string, string, string, string, bool) (string, error) {
	return "failed", context.DeadlineExceeded
}

func TestLocalAndExternalStorageFailuresAreIndependent(t *testing.T) {
	var sent []flow.Alert
	cfg := testRules{&fakeSettings{mode: "both", messenger: captureAlerts(&sent)}, policy.Rules{"source_unavailable": {Route: "messenger"}}}
	m := archivedMonitor(t, t.TempDir(), testHosts, cfg)
	m.Local = unavailableLocal{}
	at := time.Now().UTC()
	m.SourceStatus(t.Context(), "host", "native", "offline", at)
	cfg.mode = "fallback"
	m.dir = ""
	local := new(localCapture)
	m.Local = local
	m.SourceStatus(t.Context(), "host", "native", "offline", at.Add(time.Second))
	page, err := m.archive.List(t.Context(), incidents.Filter{})
	if err != nil || len(page.Items) != 2 || len(sent) != 1 || len(local.ids) != 1 {
		t.Fatal(page, err, sent, local)
	}
	first, second := page.Items[1], page.Items[0]
	if first.LocalAlarm != "failed" || first.Messenger != "accepted" || second.LocalAlarm != "queued" ||
		second.Messenger != "pending" || local.ids[0] != second.ID {
		t.Fatal(first, second)
	}
}

func TestGroupAlarmPrimaryWithLocalRelay(t *testing.T) {
	posts := make(chan string, 4)
	relay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case posts <- r.Method + " " + r.URL.Path:
		default:
			t.Error("unexpected extra request")
		}
		if r.URL.Path == "/alarm" {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusAccepted)
	}))
	defer relay.Close()
	cfg, err := control.Open("", testHosts, relay.URL, false)
	if err != nil {
		t.Fatal(err)
	}
	on, alarm, messenger := true, relay.URL+"/alarm", relay.URL+"/messenger"
	if err := cfg.Update(control.Patch{Revision: 1, Enabled: &on, MessengerEnabled: &on,
		Endpoint: &alarm, MessengerEndpoint: &messenger, ConfirmAlarm: true, ConfirmMessenger: true}); err != nil {
		t.Fatal(err)
	}
	m := archivedMonitor(t, t.TempDir(), testHosts, cfg)
	local := new(localCapture)
	m.Local = local
	at := time.Now()
	for _, status := range []string{"outage", "escalated"} {
		m.ProviderStatus(t.Context(), provider.Change{Name: "Test", Status: status, At: at})
	}
	if len(posts) != 2 || <-posts != "POST /messenger" || <-posts != "POST /alarm" {
		t.Fatal("expected a warning followed by an alarm")
	}
	if len(local.ids) != 1 || !local.critical[0] || local.rules[0] != "provider_escalation" {
		t.Fatalf("unexpected backup: %+v", local)
	}
	page, err := m.archive.List(t.Context(), incidents.Filter{})
	if err != nil || len(page.Items) != 2 || page.Items[0].LocalAlarm != "queued" || page.Items[0].Alarm != "pending" ||
		page.Items[1].LocalAlarm != "" || page.Items[1].Messenger != "accepted" {
		t.Fatal(page, err)
	}
}
