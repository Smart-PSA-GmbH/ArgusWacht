// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package behavior

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"feuerwache.local/monitor/internal/event"
	"feuerwache.local/monitor/internal/policy"
)

func workstation() (policy.Host, event.Record) {
	h := policy.Host{Name: "station", Platform: "windows", Detection: "adaptive", Instance: 2}
	e := event.Record{ID: "first", Time: time.Date(2026, 1, 1, 7, 0, 0, 0, time.UTC), Service: "rdp", Action: "login", User: `WACHE\Admin`, Device: "DESK01", IP: "::ffff:10.1.2.3", Success: true}
	return h, e
}

func TestAutomaticLocalBaseline(t *testing.T) {
	h, e := workstation()
	s, _ := Open("")
	now := e.Time
	s.now = func() time.Time { return now }
	current := func() policy.Hosts { return policy.Hosts{h.Name: h} }
	if v := s.View(current); v.Hosts[0].Started != nil {
		t.Fatal("warm-up started before receiving data")
	}
	for i := range 3 {
		now = e.Time.AddDate(0, 0, i)
		x := e
		x.Time = now
		if i > 0 {
			x.User = `wache\admin`
			x.IP = "10.1.2.55"
		}
		for range 8 {
			if a := s.Assess(h, x, policy.UnknownAccount, Context{}); a.Risk != "low" || a.Learned {
				t.Fatal(a)
			}
		}
	}
	v := s.View(current)
	if len(v.Profiles) != 1 || v.Profiles[0].Network != "10.1.2.0/24" || v.Profiles[0].Days != 3 || v.Profiles[0].Count != 24 || v.Hosts[0].Days != 2 {
		t.Fatal(v)
	}
	now = e.Time.AddDate(0, 0, 30)
	x := e
	x.Time = now.Add(8 * time.Hour)
	now = x.Time
	x.Device = "desk02"
	if a := s.Assess(h, x, policy.UnknownAccount, Context{}); a.Risk != "medium" || a.Learned || len(a.Reasons) != 2 {
		t.Fatal(a)
	}
	if a := s.Assess(h, x, policy.Allowed, Context{}); a.Risk != "medium" {
		t.Fatal("grant hid anomaly", a)
	}
	if v := s.View(current); len(v.Profiles) != 1 || v.Hosts[0].Approved != 0 || v.Hosts[0].Days != 30 {
		t.Fatal(v)
	}
	h.Critical = true
	if a := s.Assess(h, x, policy.UnknownAccount, Context{}); a.Risk != "high" {
		t.Fatal(a)
	}
	x.User = "new-account"
	x.IP = "198.51.100.27"
	h.Critical = false
	if a := s.Assess(h, x, policy.UnknownAccount, Context{}); a.Risk != "medium" {
		t.Fatal(a)
	}
	if a := s.Assess(h, x, policy.UnknownAccount, Context{Directory: "active"}); a.Risk != "low" {
		t.Fatal(a)
	}
	h.Sensitivity = "high"
	e.Time = now.Add(-8 * time.Hour)
	e.IP = "2001:db8:40:1::21"
	if a := s.Assess(h, e, policy.UnknownAccount, Context{}); a.Risk != "low" {
		t.Fatal(a)
	}
	if p := s.View(current).Profiles[2]; p.Network != "2001:db8:40:1::/64" {
		t.Fatal(p)
	}
	now = now.AddDate(0, 0, 31)
	if v := s.View(current); len(v.Profiles) != 0 {
		t.Fatal("stale candidates", v)
	}
}

func TestReviewPersistenceAndGeneration(t *testing.T) {
	h, e := workstation()
	current := func() policy.Hosts { return policy.Hosts{h.Name: h} }
	path := filepath.Join(t.TempDir(), "state", "behavior.json")
	now := e.Time
	open := func() *Store {
		s, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		s.now = func() time.Time { return now }
		return s
	}
	s := open()
	s.Assess(h, e, policy.UnknownAccount, Context{})
	if err := s.Flush(current); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(path); err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
		t.Fatal("unexpected permissions", err)
	}
	if raw, err := os.ReadFile(path); err != nil || bytes.Contains(raw, []byte("10.1.2.3")) {
		t.Fatal("raw IP in store", err)
	}
	s = open()
	id := s.View(current).Profiles[0].ID
	for _, c := range []Change{{"allow", []string{id}}, {"approve", []string{id, id}}, {"discard", nil}, {"approve", []string{id, "missing"}}} {
		if !errors.Is(s.Review(current, c), ErrReview) || s.View(current).Hosts[0].Pending != 1 {
			t.Fatal("partial review", c)
		}
	}
	s.path = filepath.Dir(path)
	change := Change{"approve", []string{id}}
	if err := s.Review(current, change); err == nil || s.View(current).Profiles[0].Approved {
		t.Fatal("failed write changed trust")
	}
	s.path = path
	if err := s.Review(current, change); err != nil {
		t.Fatal(err)
	}
	s = open()
	if err := s.Review(current, change); !errors.Is(err, ErrReview) {
		t.Fatal("stale review")
	}
	if a := s.Assess(h, e, policy.UnknownAccount, Context{}); !a.Learned || a.Risk != "low" {
		t.Fatal(a)
	}
	if a := s.Assess(h, e, policy.OutsideNetwork, Context{}); a.Risk != "critical" {
		t.Fatal(a)
	}
	if a := s.Assess(h, e, policy.Allowed, Context{Directory: "disabled"}); a.Risk != "high" {
		t.Fatal(a)
	}
	if p := s.View(current).Profiles[0]; p.Count != 2 {
		t.Fatal("incidents changed frequency", p)
	}
	now = now.AddDate(0, 0, 60)
	if v := s.View(current); v.Hosts[0].Approved != 1 {
		t.Fatal(v)
	}
	h.Instance++
	if v := s.View(current); v.Hosts[0].Started != nil || len(v.Profiles) != 0 {
		t.Fatal("alias reused a profile", v)
	}
	e.Time = now
	s.Assess(h, e, policy.UnknownAccount, Context{})
	id = s.View(current).Profiles[0].ID
	if err := s.Review(current, Change{"discard", []string{id}}); err != nil || len(open().View(current).Profiles) != 0 {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(path); err == nil {
		t.Fatal("corrupt store accepted")
	}
}

func TestNoTrustFromIncompleteOrSuspiciousEvents(t *testing.T) {
	h, e := workstation()
	s, _ := Open("")
	now := e.Time
	s.now = func() time.Time { return now }
	for _, c := range []Context{{AfterBan: true}, {Unusual: true}, {Directory: "disabled"}, {Signals: Signals{AfterFailures: true}}} {
		if a := s.Assess(h, e, policy.Allowed, c); a.Risk == "low" {
			t.Fatal(a)
		}
	}
	for _, d := range []time.Duration{-72 * time.Hour, 90 * 24 * time.Hour} {
		e.Time = now.Add(d)
		s.Assess(h, e, policy.UnknownAccount, Context{})
	}
	e.Time = now
	e.IP = ""
	s.Assess(h, e, policy.UnknownAccount, Context{})
	e.Success = false
	s.Assess(h, e, policy.Failed, Context{})
	v := s.View(func() policy.Hosts { return policy.Hosts{h.Name: h} })
	if len(v.Profiles) > 0 || v.Hosts[0].Days != 0 {
		t.Fatal(v)
	}
}

func TestSequenceCannotReplaceIndependentFindings(t *testing.T) {
	h := policy.Host{Name: "station", Platform: "linux", Detection: "adaptive"}
	s, err := Open("")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		service, action, scope string
		ctx                    Context
		code                   string
		allowModelRoute        bool
	}{
		{"mqtt", "subscribe", "station/+", Context{}, "mqtt_wildcard", true},
		{"kubernetes", "get", "ns/secrets/item/-", Context{}, "sensitive_resource", true},
		{"kubernetes", "create", "ns/rolebindings/item/-", Context{}, "privilege_change", true},
		{"keycloak", "user_update", "realm", Context{}, "admin_action", true},
		{"keycloak", "role_assign", "realm", Context{Directory: "disabled"}, "disabled_account", false},
		{"keycloak", "role_assign", "realm", Context{Signals: Signals{Escalation: true}}, "escalation_after_failures", false},
		{"kubernetes", "get", "ns/secrets/item/-", Context{Signals: Signals{LateralSecrets: true}}, "lateral_secrets", false},
	} {
		t.Run(tc.code, func(t *testing.T) {
			e := event.Record{Time: time.Now(), Service: tc.service, Action: tc.action, Scope: tc.scope, User: "user", Success: true}
			if e.Service == "mqtt" {
				e.ClientID = "screen"
			}
			normal := s.Preview(h, e, policy.UnknownAccount, tc.ctx)
			tc.ctx.Unusual = true
			unusual := s.Preview(h, e, policy.UnknownAccount, tc.ctx)
			if normal.Code != tc.code || unusual.Code != tc.code || normal.Reasons[0] != unusual.Reasons[0] ||
				unusual.SequenceHint != tc.allowModelRoute || (normal.Risk == "critical") != (unusual.Risk == "critical") {
				t.Fatalf("without model %+v, with model %+v", normal, unusual)
			}
		})
	}
}
