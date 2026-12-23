// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package transformer

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"
)

func siteSample() [][]string {
	// Complete and shorter workflows are kept in separate groups.
	var rows [][]string
	for range 4 {
		for i, path := range []string{"", "rdp.login.ok ", "ssh.login.ok rdp.login.ok ", "ssh.login.ok rdp.login.ok ", "rdp.login.ok ", ""} {
			for _, task := range []string{"php.roster_read.ok java.roster_export.ok", "php.vehicle_read.ok java.vehicle_export.ok"} {
				row := path + "keycloak.login.ok javascript.dashboard_open.ok " + task
				if i < 3 {
					row += " javascript.dashboard_close.ok"
				} else if i == 5 {
					row = strings.TrimPrefix(row, "keycloak.login.ok ") + " javascript.dashboard_close.ok"
				}
				rows = append(rows, strings.Fields(row))
			}
		}
	}
	return rows
}

func TestSiteModelLearning(t *testing.T) {
	rows := siteSample()
	m, report, err := TrainSite(t.Context(), rows)
	if err != nil {
		t.Fatal(err, report)
	}
	if report.Sessions != 48 || report.Training != 24 || report.Selection != 8 || report.Calibration != 8 || report.Validation != 8 || report.Patterns != 12 ||
		report.Known != 24 || report.Unseen != 0 || report.Flagged > 1 ||
		report.Before <= report.After || report.ValidationLoss >= math.Log(float64(report.Vocabulary)) ||
		report.Threshold <= 0 || report.Threshold > .10 || report.Epochs != m.training.Epochs ||
		report.Vocabulary != len(m.tokens) || report.Parameters+Heads != len(m.weights) || report.ValidationLoss >= report.BaselineLoss {
		t.Fatalf("unexpected report: %+v", report)
	}
	// Separate final checks. The new path and the out-of-order export
	// were used neither for gradient updates nor for threshold selection.
	history := []string{"rdp.login.ok", "ssh.login.ok", "keycloak.login.ok"}
	normal, ok := m.Score(history, "javascript.dashboard_open.ok")
	odd, known := m.Score(history, "java.roster_export.ok")
	t.Logf("normal=%.4f out-of-order=%.4f calibration=%+v", normal, odd, report)
	if !ok || !known || !(normal >= report.Threshold && odd < report.Threshold) {
		t.Fatalf("normal=%g, unusual=%g, report=%+v", normal, odd, report)
	}
	if _, ok := m.Score(history, "unseen.request.ok"); ok {
		t.Fatal("unknown action was scored")
	}
	raw := serialize(t, m)
	loaded, err := Load(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if p, ok := loaded.Score(history, "java.roster_export.ok"); !ok || p != odd {
		t.Fatal("round-trip changed the score")
	}
	again, second, err := TrainSite(t.Context(), rows)
	if err != nil || report != second || !bytes.Equal(raw, serialize(t, again)) {
		t.Fatal("site training is not reproducible", err)
	}
}

func TestSiteIndependentServiceSequences(t *testing.T) {
	// A second, separate installation with MQTT updates and Kubernetes
	// inventory checks. No token, weight or threshold from the portal test.
	var rows [][]string
	for range 8 {
		for _, prefix := range []string{"", "ssh.login.ok "} {
			for _, workflow := range []string{
				"mqtt.connect.ok mqtt.subscribe.ok mqtt.publish.ok",
				"kubernetes.list.ok kubernetes.get.ok kubernetes.patch.ok",
				"mqtt.connect.ok mqtt.subscribe.ok mqtt.publish.ok mqtt.publish.ok",
				"kubernetes.list.ok kubernetes.get.ok kubernetes.patch.ok kubernetes.get.ok",
			} {
				rows = append(rows, strings.Fields(prefix+workflow))
			}
		}
		for _, prefix := range []string{"", "ssh.login.ok "} {
			rows = append(rows, strings.Fields(prefix+"mqtt.connect.ok mqtt.subscribe.ok mqtt.publish.ok mqtt.publish.ok mqtt.publish.ok"),
				strings.Fields(prefix+"kubernetes.list.ok kubernetes.get.ok kubernetes.patch.ok kubernetes.get.ok kubernetes.patch.ok"))
		}
	}
	m, report, err := TrainSite(t.Context(), rows)
	if err != nil {
		t.Fatal(err, report)
	}
	for _, trial := range []struct{ context, normal, unusual string }{
		{"mqtt.connect.ok", "mqtt.subscribe.ok", "kubernetes.patch.ok"},
		{"kubernetes.list.ok", "kubernetes.get.ok", "mqtt.publish.ok"},
	} {
		history := []string{trial.context}
		normal, a := m.Score(history, trial.normal)
		unusual, b := m.Score(history, trial.unusual)
		t.Logf("%s normal=%.4f out-of-order=%.4f threshold=%.4f", trial.context, normal, unusual, report.Threshold)
		if !a || !b || normal < report.Threshold || unusual >= report.Threshold {
			t.Fatalf("unexpected verdict: %v, %+v", trial, report)
		}
	}
}

func TestSiteNonAdjacentContext(t *testing.T) {
	// Both exports have the same two preceding actions. A detector using
	// only the preceding event or its global frequency cannot distinguish them.
	var rows [][]string
	for range 10 {
		for _, prefix := range []string{
			"keycloak.login.ok ", "rdp.login.ok keycloak.login.ok ", "ssh.login.ok keycloak.login.ok ",
			"interactive.login.ok rdp.login.ok keycloak.login.ok ", "network.login.ok ssh.login.ok keycloak.login.ok ", "",
		} {
			for _, kind := range []string{"roster", "vehicle"} {
				row := prefix + "javascript.dashboard_open.ok php." + kind + "_read.ok javascript.export_open.ok php.access_check.ok java." + kind + "_export.ok"
				rows = append(rows, strings.Fields(row))
			}
		}
	}
	m, report, err := TrainSite(t.Context(), rows)
	if err != nil {
		t.Fatal(err, report)
	}
	for _, trial := range []struct{ read, wrong string }{{"roster", "vehicle"}, {"vehicle", "roster"}} {
		history := strings.Fields("network.login.ok rdp.login.ok keycloak.login.ok javascript.dashboard_open.ok php." + trial.read + "_read.ok javascript.export_open.ok php.access_check.ok")
		normal, a := m.Score(history, "java."+trial.read+"_export.ok")
		unusual, b := m.Score(history, "java."+trial.wrong+"_export.ok")
		t.Logf("%s matching=%.4f swapped=%.4f threshold=%.4f", trial.read, normal, unusual, report.Threshold)
		if !a || !b || normal < report.Threshold || unusual >= report.Threshold {
			t.Fatalf("context dependency was not learned: %v, %+v", trial, report)
		}
	}
}

func TestSiteSplitChronologyAndBoundedCopies(t *testing.T) {
	rows := siteSample()
	for range 100 {
		rows = append(rows, rows[0], rows[11])
	}
	d, err := siteSplit(t.Context(), rows)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.train) != siteCopies+5*4 || len(d.validation) != siteCopies+4 {
		t.Fatal(d.report())
	}
	seen := map[string]int{}
	for i, group := range [][][]string{d.train, d.selection, d.calibration, d.validation} {
		for _, s := range group {
			key := strings.Join(s, " ")
			if g, ok := seen[key]; ok && g != i {
				t.Fatal("split leaked a pattern")
			}
			seen[key] = i
		}
	}
	for i, row := range rows[:12] {
		if seen[strings.Join(row, " ")] != max(0, (i-4)/2) {
			t.Fatalf("incorrect chronological group %d", i)
		}
	}
	for range siteSessions {
		rows = append(rows, rows[0])
	}
	if _, r, err := TrainSite(t.Context(), rows); !errors.Is(err, ErrInsufficientSiteData) || r.Sessions != siteCopies {
		t.Fatal(r, err)
	}
}

func TestSiteValidationCoverageAndThreshold(t *testing.T) {
	m := &Model{ids: map[string]int{"a.read.ok": 0, "b.read.ok": 1, "c.read.ok": 2, "d.read.ok": 3},
		tokens: []string{"a.read.ok", "b.read.ok", "c.read.ok", "d.read.ok"}, weights: make([]float64, parameterCount(4))}
	copy(unpack(m.weights, 4).outputBias, []float64{-9, -6, -4, 0})
	rows := [][]string{}
	for i := range 100 {
		rows = append(rows, []string{m.tokens[3], m.tokens[min(i, 3)]})
	}
	rows = append(rows, []string{"test.event.ok", "a.read.ok", "b.read.ok"})
	prior := sitePrior(rows[:100])
	r, err := m.measureSite(t.Context(), rows, prior)
	if err != nil || r.known != 101 || r.unseen != 1 || len(r.unique) != 5 {
		t.Fatal(r, err)
	}
	if siteThreshold(r.unique, 4) != .0625 || siteThreshold([]float64{.8, .8}, 4) != .10 || siteThreshold([]float64{.8, .8}, 20) != .05 {
		t.Fatal("threshold bounds")
	}
	if _, err := m.measureSite(t.Context(), rows[3:12], prior); !errors.Is(err, ErrInsufficientSiteData) {
		t.Fatal("copies passed as distinct data", err)
	}
	if _, err := m.measureSite(t.Context(), rows[:7], prior); !errors.Is(err, ErrInsufficientSiteData) {
		t.Fatal(err)
	}
	unpack(m.weights, 4).outputBias[0] = math.NaN()
	if _, err := m.measureSite(t.Context(), rows, prior); !errors.Is(err, ErrSiteValidation) {
		t.Fatal(err)
	}
}

func TestSiteAbstains(t *testing.T) {
	rows := siteSample()
	for _, bad := range [][][]string{
		nil, rows[:31], slices.Repeat(rows[:3], 12),
		append(rows, []string{"ssh.login.ok"}),
		append(rows, []string{"ssh.login.ok", "ssh.login.failed"}),
		append(rows, []string{"ssh.login.ok", "account@example.org"}),
		append(rows, slices.Repeat(rows[0], 4)),
	} {
		if m, _, err := TrainSite(t.Context(), bad); m != nil || !errors.Is(err, ErrInsufficientSiteData) {
			t.Fatal("accepted unsuitable training data", err)
		}
	}
	for i := 10; i < len(rows); i += 12 {
		rows[i] = []string{"unseen.connect.ok", "unseen.read.ok"}
		rows[i+1] = []string{"unseen.connect.ok", "unseen.write.ok"}
	}
	if m, r, err := TrainSite(t.Context(), rows); m != nil || !errors.Is(err, ErrSiteValidation) || r.Unseen != 8 || r.Known != 0 {
		t.Fatal("unseen validation data accepted", err, r)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if m, _, err := TrainSite(ctx, rows); m != nil || !errors.Is(err, context.Canceled) {
		t.Fatal("cancellation ignored", err)
	}
	var large [][]string
	for i := range siteVocabulary * 2 {
		large = append(large, []string{"ssh.login.ok", fmt.Sprintf("api.action_%d.ok", i)})
	}
	if m, _, err := TrainSite(t.Context(), large); m != nil || !errors.Is(err, ErrSiteValidation) {
		t.Fatal("vocabulary limit ignored", err)
	}
}
