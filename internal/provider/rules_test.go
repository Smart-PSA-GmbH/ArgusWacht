// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package provider

import (
	"errors"
	"testing"
	"testing/synctest"
	"time"
)

func TestPerPageRules(t *testing.T) {
	dir := t.TempDir()
	m := openMonitor(t, dir)
	rules := Rules{Warning: "messenger", Alarm: "alarm", Minutes: 5, Recovery: "local", OutageOnly: true}
	for _, id := range []string{"unknown", "divera", "collact"} {
		if _, err := m.SetRules(1, id, &rules); err == nil {
			t.Errorf("%s unexpectedly supports outage only", id)
		}
	}
	for _, bad := range []Rules{
		{Warning: "alarm", Alarm: "alarm", Minutes: 4, Recovery: "local"},
		{Warning: "alarm", Alarm: "alarm", Minutes: 1441, Recovery: "local"},
		{Warning: "other", Alarm: "alarm", Minutes: 5, Recovery: "local"},
		{Warning: "alarm", Alarm: "", Minutes: 5, Recovery: "local"},
		{Warning: "alarm", Alarm: "alarm", Minutes: 5, Recovery: ""},
	} {
		if _, err := m.SetRules(1, "alamos", &bad); err == nil {
			t.Fatal("invalid provider settings accepted", bad)
		}
	}
	v, err := m.SetRules(1, "alamos", &rules)
	if err != nil || v.Revision != 2 {
		t.Fatal(err, v)
	}
	if _, err = m.SetRules(1, "alamos", nil); !errors.Is(err, ErrConflict) {
		t.Fatal("stale revision accepted")
	}
	for _, p := range v.Providers {
		if p.Enabled {
			t.Fatal("rules enabled polling")
		}
		if p.ID != "alamos" {
			if p.Rules != nil {
				t.Fatal("custom rules leaked to other provider")
			}
			continue
		}
		if p.Rules == nil || *p.Rules != rules {
			t.Fatal("missing saved rule")
		}
		p.Rules.Minutes = 17
	}
	if v, err = m.SetRules(2, "alamos", &rules); err != nil || v.Revision != 2 {
		t.Fatal("view mutated provider", err)
	}
	if _, err = m.Set(2, "alamos", true); err != nil {
		t.Fatal(err)
	}
	if _, err = m.Set(3, "alamos", false); err != nil {
		t.Fatal(err)
	}
	m = openMonitor(t, dir)
	if m.cfg.Rules["alamos"] != rules || len(m.cfg.Enabled) != 0 {
		t.Fatal("wrong settings on restart")
	}
	if _, err = m.SetRules(4, "alamos", nil); err != nil {
		t.Fatal(err)
	}
	if m = openMonitor(t, dir); len(m.cfg.Rules) != 0 || m.cfg.Revision != 5 {
		t.Fatal("reset not persisted")
	}
}

func TestAlamosEscalationAndInheritance(t *testing.T) {
	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		m := openMonitor(t, dir)
		rules := Rules{Warning: "messenger", Alarm: "alarm", Minutes: 5, Recovery: "local", OutageOnly: true}
		if _, err := m.SetRules(1, "alamos", &rules); err != nil {
			t.Fatal(err)
		}
		if _, err := m.Set(2, "alamos", true); err != nil {
			t.Fatal(err)
		}
		step := func(status, want string, custom bool) {
			t.Helper()
			w := m.items["alamos"]
			c, send := m.record(t.Context(), w, w.changed, report{status: status}, nil, 20*time.Minute)
			if send != (want != "") || c.Status != want || w.view.Status != status {
				t.Fatalf("observed %s, expected %q, got %+v", status, want, c)
			}
			if !send {
				return
			}
			if (c.Rules != nil) != custom {
				t.Fatalf("wrong provider policy: %+v", c)
			}
			if custom && (c.Rules.Get("provider_escalation").Threshold != 5 || c.Rules.Get("provider_unavailable").Route != "messenger" || c.Rules.Get("provider_escalation").Route != "alarm") {
				t.Fatal(c.Rules)
			}
		}
		step("degraded", "", true)
		time.Sleep(10 * time.Minute)
		step("outage", "outage", true)
		time.Sleep(5*time.Minute - time.Second)
		step("outage", "", true)
		time.Sleep(time.Second)
		m = openMonitor(t, dir)
		step("outage", "escalated", true)
		time.Sleep(5 * time.Minute)
		step("outage", "", true)
		step("operational", "operational", true)
		step("outage", "outage", true)
		time.Sleep(5 * time.Minute)
		step("degraded", "", true)
		step("outage", "", true)
		time.Sleep(5 * time.Minute)
		step("outage", "escalated", true)
		step("operational", "operational", true)
		if _, err := m.SetRules(3, "alamos", nil); err != nil {
			t.Fatal(err)
		}
		step("degraded", "degraded", false)
		time.Sleep(5 * time.Minute)
		step("outage", "", false)
		time.Sleep(15 * time.Minute)
		step("outage", "escalated", false)
	})
}
