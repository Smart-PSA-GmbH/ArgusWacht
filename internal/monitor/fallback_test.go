// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package monitor

import (
	"context"
	"errors"
	"testing"
	"time"

	"feuerwache.local/monitor/internal/flow"
	"feuerwache.local/monitor/internal/incidents"
	"feuerwache.local/monitor/internal/policy"
)

type localCapture struct {
	ids      []string
	rules    []string
	rejected bool
}

func (s *localCapture) Failed(id, host, service, rule string, rejected bool) error {
	s.ids = append(s.ids, id)
	s.rules = append(s.rules, rule)
	s.rejected = rejected
	return nil
}

func TestFallbackOnlyForFailedCriticalAlarm(t *testing.T) {
	for _, test := range []struct {
		name              string
		err               error
		preview, rejected bool
		want              int
	}{
		{"accepted", nil, false, false, 0},
		{"preview", nil, true, false, 0},
		{"timeout", context.DeadlineExceeded, false, false, 1},
		{"not accepted", flow.Rejected(503), false, true, 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			for _, mode := range []string{"manual", "adaptive"} {
				h := testHosts["host"]
				h.Detection = mode
				send := func(context.Context, flow.Alert) error { return test.err }
				if test.preview {
					send = nil
				}
				cfg := testRules{&fakeSettings{send: send, messenger: func(context.Context, flow.Alert) error { return errors.New("messenger failed") }},
					policy.Rules{"repeated_login_failures": {Route: "both", Threshold: 3}, "brute_force": {Route: "both", Threshold: 10}}}
				m, err := New(policy.Hosts{h.Name: h}, logger, t.TempDir(), cfg, nil)
				if err != nil {
					t.Fatal(err)
				}
				db, err := incidents.Open(t.TempDir())
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { db.Close() })
				if err = m.Attach(db); err != nil {
					t.Fatal(err)
				}
				fallback := &localCapture{}
				m.Fallback = fallback
				now := time.Now().UTC()
				for n := 1; n <= 10; n++ {
					e := allowedLogin(h.Name, n)
					e.Success = false
					e.Time = now.Add(time.Duration(n-12) * time.Second)
					if err := m.Process(t.Context(), h.Name, e); err != nil {
						t.Fatal(err)
					}
					if n < 10 && len(fallback.ids) != 0 {
						t.Fatal("medium warning caused fallback", mode, n)
					}
				}
				if len(fallback.ids) != test.want || test.want > 0 && (fallback.rules[0] != "brute_force" || fallback.rejected != test.rejected || len(fallback.ids[0]) != 24) {
					t.Fatalf("%s: wrong fallback %+v", mode, fallback)
				}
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
	f.m.Fallback = fallback
	o, _ := availabilityFixture(t, f)
	at := time.Now().UTC()
	for _, s := range []int{0, 90, 389, 390, 400, 700} {
		o.check(t.Context(), at.Add(time.Duration(s)*time.Second))
	}
	if len(fallback.ids) != 1 || fallback.rules[0] != "server_escalation" {
		t.Fatal("wrong fallback sequence", fallback)
	}
}
