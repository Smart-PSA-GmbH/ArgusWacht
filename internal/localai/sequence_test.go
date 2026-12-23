// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package localai

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"feuerwache.local/monitor/internal/transformer"
)

func TestSiteTokenCompatibility(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "site-model.json")
	m := openSite(t, dir)
	history := []string{"kubernetes.get_pods.ok"}
	next := "kubernetes.patch_rbac.ok"
	for _, classes := range []bool{false, true} {
		want := []string{"kubernetes.get.ok", "kubernetes.patch.ok"}
		if classes {
			want = []string{history[0], next}
		}
		rows := strings.Repeat(strings.Join(want, " ")+"\n", 24)
		model, _, err := transformer.Train(t.Context(), strings.NewReader(rows), 1, 42)
		if err != nil {
			t.Fatal(err)
		}
		s := Status{Mode: "active", ResourceClasses: classes, TrainedAt: time.Now().UTC().Format(time.RFC3339),
			Report: &transformer.SiteReport{Sessions: 32, Training: 24, Validation: 8, Known: 8, Threshold: 0.1}}
		if err := m.save(s, model); err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(path)
		if err != nil || bytes.Contains(raw, []byte("resource_classes")) != classes {
			t.Fatal("legacy snapshot format changed", err)
		}
		m = openSite(t, dir)
		action(t, m, "shadow")
		m = openSite(t, dir)
		v, sequence := m.PredictSite(history, next)
		p, ok := model.Score(want[:1], want[1])
		if !ok || !v.Known || !v.Shadow || v.Probability != p || !slices.Equal(sequence, want) || history[0] != "kubernetes.get_pods.ok" {
			t.Fatalf("resource_classes=%t: score=%+v sequence=%v", classes, v, sequence)
		}
		if m.Predict([]string{"kubernetes.get_secrets.ok"}, next).Known == classes {
			t.Fatal("unseen resource class changed compatibility policy")
		}
	}
}
