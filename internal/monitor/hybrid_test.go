// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package monitor

import (
	"encoding/json"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"feuerwache.local/monitor/internal/flow"
	"feuerwache.local/monitor/internal/incidents"
	"feuerwache.local/monitor/internal/policy"
)

type testPredictor struct {
	name        string
	size        int
	probability float64
	known       bool
	contexts    [][]string
}

func (m *testPredictor) Name() string     { return m.name }
func (m *testPredictor) ContextSize() int { return m.size }
func (m *testPredictor) Score(history []string, next string) (float64, bool) {
	m.contexts = append(m.contexts, slices.Clone(history))
	return m.probability, m.known && len(history) > 0
}

func TestHybridContextAndKnownVotes(t *testing.T) {
	a := &testPredictor{name: "neural", size: 5, known: true}
	b := &testPredictor{name: "frequency", size: 3, known: true}
	model := Combine(a, b)
	if Combine(nil, nil) != nil || Combine(a, nil) != a || Combine(nil, b) != b || model.ContextSize() != 5 {
		t.Fatal("invalid combination")
	}
	history := []string{"a", "b", "c", "d", "e", "f"}
	for _, c := range []struct {
		x, y                  float64
		known, flag, conflict bool
	}{
		{0.05, 0.07, true, true, false},
		{0.01, UnusualThreshold, true, false, true},
		{0.8, 0.05, true, false, true},
		{0.2, 0.4, true, false, false},
		{0.03, math.NaN(), true, true, false},
		{2, 0.2, true, false, false},
		{-1, math.Inf(1), false, false, false},
	} {
		a.probability, b.probability = c.x, c.y
		v := predict(model, history, "g")
		p, ok := v.statistic()
		if ok != c.known || (ok && p < UnusualThreshold) != c.flag || v.split() != c.conflict {
			t.Fatalf("%+v => %+v", c, v)
		}
		if _, err := json.Marshal(v); err != nil {
			t.Fatal(err)
		}
	}
	if len(a.contexts) != 7 || len(b.contexts) != 7 || !slices.Equal(a.contexts[0], history[1:]) || !slices.Equal(b.contexts[0], history[3:]) {
		t.Fatalf("window mismatch: %v %v", a.contexts, b.contexts)
	}
	a.probability, b.probability = 0.05, 0.9
	b.known = false
	if p, ok := model.Score(history, "g"); !ok || p != 0.05 {
		t.Fatalf("single vote %v %v", p, ok)
	}
	a.known = false
	if _, ok := model.Score(history, "g"); ok {
		t.Fatal("two missing votes cannot constitute agreement")
	}
}

func TestHybridArchiveFeedbackAndRestart(t *testing.T) {
	dir := t.TempDir()
	h := testHosts["host"]
	h.Detection = "adaptive"
	hosts := policy.Hosts{"host": h}
	var alarms, warnings []flow.Alert
	cfg := &fakeSettings{send: captureAlerts(&alarms), messenger: captureAlerts(&warnings)}
	a := &testPredictor{name: "neural", size: 5, probability: 0.01, known: true}
	b := &testPredictor{name: "frequency", size: 3, probability: 0.5, known: true}
	open := func() *Monitor {
		m, err := New(hosts, logger, filepath.Join(dir, "alerts"), cfg, Combine(a, b))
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
	m := open()
	start := time.Now().UTC().Add(-30 * time.Second)
	emit := func(i int) {
		e := allowedLogin("host", i)
		e.Time = start.Add(time.Duration(i) * time.Second)
		emitArchived(t, m, "host", e)
	}
	latest := func() incidents.Event {
		p, err := m.archive.List(t.Context(), incidents.Filter{Level: "all", Limit: 1})
		if err != nil || len(p.Items) != 1 || p.Items[0].Analysis == nil {
			t.Fatalf("%+v, %v", p, err)
		}
		return p.Items[0]
	}
	emit(1)
	first := latest()
	if first.Analysis.Score != 0 || len(first.Analysis.Models) != 2 || first.Analysis.Models[0].Known {
		t.Fatalf("missing first context: %+v", first.Analysis)
	}
	emit(2)
	conflict := latest()
	if conflict.Risk != "low" || conflict.Analysis.Score != 5 || conflict.Route != "local" || len(warnings) != 0 || !strings.Contains(conflict.Analysis.Explanation, "uneinig") {
		t.Fatalf("disagreement: %+v", conflict)
	}
	profiles := m.store.View(func() policy.Hosts { return hosts }).Profiles
	if len(profiles) != 1 || profiles[0].Count != 1 {
		t.Fatalf("learned disputed sequence %+v", profiles)
	}
	b.probability = 0.03
	emit(3)
	unusual := latest()
	if unusual.Rule != "unusual_sequence" || unusual.Analysis.Score != 40 || len(warnings) != 1 || unusual.Messenger != "accepted" || len(alarms) != 0 {
		t.Fatalf("unexpected agreement %+v", unusual)
	}
	if raw, err := json.Marshal(unusual.Analysis); err != nil || strings.Contains(string(raw), "ops") || strings.Contains(string(raw), "10.1.1.1") || strings.Contains(string(raw), "duty") {
		t.Fatal("sensitive values in model evidence")
	}
	f, err := m.archive.SetFeedback(t.Context(), unusual.Seq, unusual.ID, "false_positive", 0)
	if err != nil || f.Revision != 1 {
		t.Fatal(f, err)
	}
	m.archive.Close()
	m = open()
	emit(3)
	saved := latest()
	if len(a.contexts) != 3 || len(b.contexts) != 3 || len(warnings) != 1 || saved.Feedback == nil || saved.Feedback.Label != "false_positive" || saved.Analysis.Score != 40 {
		t.Fatal("duplicate evaluation, notification or lost review")
	}
	emit(4)
	if len(a.contexts[3]) != 3 || len(b.contexts[3]) != 3 || latest().Rule != "unusual_sequence" {
		t.Fatal("feedback changed scoring or lost context")
	}
}

func TestHybridCannotChangeLoginRules(t *testing.T) {
	for _, p := range []float64{0.01, 0.8} {
		dir := t.TempDir()
		h := testHosts["host"]
		h.Detection = "adaptive"
		hosts := policy.Hosts{"host": h}
		var alarms, warnings []flow.Alert
		cfg := &fakeSettings{send: captureAlerts(&alarms), messenger: captureAlerts(&warnings)}
		m := archivedMonitor(t, dir, hosts, cfg)
		m.model = Combine(&testPredictor{name: "one", size: 5, probability: p, known: true}, &testPredictor{name: "two", size: 3, probability: 0.02, known: true})
		for i := 1; i <= 11; i++ {
			e := allowedLogin("host", i)
			e.Success = i == 11
			emitArchived(t, m, "host", e)
		}
		if len(warnings) != 1 || warnings[0].Reason != "repeated_login_failures" || len(alarms) != 2 || alarms[0].Reason != "brute_force" || alarms[1].Reason != "possible_account_takeover" {
			t.Fatalf("unexpected rule changes %+v %+v", alertsForTest(alarms), alertsForTest(warnings))
		}
		page, err := m.archive.List(t.Context(), incidents.Filter{Level: "all"})
		if err != nil || len(page.Items) != 11 {
			t.Fatal(err)
		}
		for i, item := range page.Items {
			total := 0
			for _, f := range item.Analysis.Factors {
				total += f.Points
			}
			if item.Analysis.Score != total || total < 0 || total > 100 || (total >= 80) != (i < 2) {
				t.Fatalf("invalid points for %+v", item)
			}
		}
	}
}

func alertsForTest(in []flow.Alert) []string {
	var reasons []string
	for _, a := range in {
		reasons = append(reasons, a.Reason)
	}
	return reasons
}
