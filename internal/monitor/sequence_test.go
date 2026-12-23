// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package monitor

import (
	"slices"
	"strings"
	"testing"
	"time"

	"feuerwache.local/monitor/internal/event"
	"feuerwache.local/monitor/internal/incidents"
)

type siteSequenceProbe struct {
	testPredictor
	legacy bool
}

func (m *siteSequenceProbe) Tracking() bool { return true }

func (m *siteSequenceProbe) PredictSite(history []string, next string) (incidents.ModelValue, []string) {
	labels := append(slices.Clone(history), next)
	if m.legacy {
		for i, token := range labels {
			labels[i] = event.LegacySequenceToken(token)
		}
	}
	return incidents.ModelValue{Name: "probe", Shadow: true}, labels
}

func TestSiteSequenceAcrossTrainingAndRestart(t *testing.T) {
	hosts := workloadHosts(t, `
		{"service":"kubernetes","action":"get","user":"test","scope":"private/pods/pod-name/log"},
		{"service":"kubernetes","action":"get","user":"test","scope":"private/secrets/secret-name/-"}`)
	db, err := incidents.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	open := func(model Scorer) *Monitor {
		t.Helper()
		m, err := New(hosts, logger, "", &fakeSettings{}, model)
		if err != nil {
			t.Fatal(err)
		}
		if err := m.Attach(db); err != nil {
			t.Fatal(err)
		}
		return m
	}
	start := time.Now().UTC().Add(-2 * time.Minute)
	probe := &siteSequenceProbe{testPredictor: testPredictor{size: 16}, legacy: true}
	m := open(probe)
	check := func(id, scope string, offset time.Duration, short bool, want ...string) {
		t.Helper()
		e := event.Record{ID: id, Time: start.Add(offset), Service: "kubernetes", Action: "get", Scope: scope, User: "test", Success: true}
		emitArchived(t, m, "node", e)
		p, err := db.List(t.Context(), incidents.Filter{Level: "all", Limit: 1})
		if err != nil || len(p.Items) != 1 || p.Items[0].Analysis == nil {
			t.Fatal(err, p)
		}
		a := p.Items[0].Analysis
		if !slices.Equal(a.Sequence, want) || strings.Contains(a.Explanation, "weniger als eine Minute") != short || a.Score != 0 {
			t.Fatalf("unexpected explanation or sequence: %+v", a)
		}
	}
	const pod, secret = "private/pods/pod-name/log", "private/secrets/secret-name/-"
	const pods, secrets, generic = "kubernetes.get_pods.ok", "kubernetes.get_secrets.ok", "kubernetes.get.ok"
	check("one", pod, 0, false, generic)
	probe.legacy = false
	check("two", secret, time.Second, true, pods, secrets)
	training, err := db.TrainingSessions(t.Context())
	if err != nil || len(training) != 1 || !slices.Equal(training[0], []string{pods, secrets}) {
		t.Fatal(err, training)
	}
	m = open(probe)
	check("three", pod, 61*time.Second, false, pods, secrets, pods)
	m = open(&testPredictor{name: "explicit", size: 16})
	check("four", secret, 62*time.Second, false, generic, generic, generic, generic)
}
