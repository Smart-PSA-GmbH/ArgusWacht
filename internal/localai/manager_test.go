// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package localai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

type sampleSource func(context.Context) ([][]string, error)

func (f sampleSource) TrainingSessions(ctx context.Context) ([][]string, error) { return f(ctx) }

func samples(context.Context) ([][]string, error) {
	var rows [][]string
	for range 8 {
		for i, via := range []string{"", "rdp.login.ok ", "ssh.login.ok rdp.login.ok ", "ssh.login.ok rdp.login.ok ", "rdp.login.ok ", ""} {
			for _, name := range []string{"roster", "vehicle"} {
				row := via + "keycloak.login.ok javascript.dashboard_open.ok php." + name + "_read.ok java." + name + "_export.ok"
				if i < 3 {
					row += " javascript.dashboard_close.ok"
				} else if i == 5 {
					row = strings.TrimPrefix(row, "keycloak.login.ok ") + " javascript.dashboard_close.ok"
				}
				rows = append(rows, strings.Fields(row))
			}
		}
	}
	return rows, nil
}

func openSite(t *testing.T, dir string) *Manager {
	t.Helper()
	m, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	return m
}
func action(t *testing.T, m *Manager, what string) {
	t.Helper()
	if err := m.Action(what, m.Status().Version); err != nil {
		t.Fatal(err)
	}
}

func TestLifecycleAndRecovery(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "site-model.json")
	m := openSite(t, dir)
	if m.Status().Mode != "collecting" || m.Predict(nil, "ssh.login.ok").Known {
		t.Fatal("untrained model produced a score")
	}
	m.fit(t.Context(), sampleSource(samples))
	s := m.Status()
	if s.Mode != "shadow" || s.Report == nil || s.ModelID == "" || s.ModelID == s.Version || !s.ResourceClasses {
		t.Fatalf("no candidate: %+v", s)
	}
	first := s.Report.Threshold
	s.Report.Threshold = 0
	if m.Status().Report.Threshold != first {
		t.Fatal("caller changed threshold")
	}
	history := []string{"keycloak.login.ok"}
	target := "javascript.dashboard_open.ok"
	v := m.Predict(history, target)
	if v.ModelID != s.ModelID || !v.Known || !v.Shadow || v.Unusual || len(v.Expected) != 3 || v.Expected[0].Token != target {
		t.Fatal(v)
	}
	for i, w := range v.Expected {
		if i > 0 && w.Probability > v.Expected[i-1].Probability {
			t.Fatal("unsorted alternatives")
		}
		p, ok := m.model.Score(history, w.Token)
		if !ok || p != w.Probability {
			t.Fatal("explanation differs from forward pass")
		}
	}
	if unknown := m.Predict(history, "unseen.action.ok"); unknown.ModelID != s.ModelID || unknown.Known || m.Status().Scored != 1 || m.Status().Seen != 2 {
		t.Fatal("wrong abstention count")
	}
	fi, err := os.Stat(path)
	if err != nil || runtime.GOOS != "windows" && fi.Mode().Perm() != 0600 {
		t.Fatal(fi, err)
	}
	action(t, m, "activate")
	if m.Action("disable", s.Version) == nil || m.Action("train", m.Status().Version) == nil {
		t.Fatal("stale action or retraining in active mode accepted")
	}
	m = openSite(t, dir)
	v = m.Predict(history, target)
	if v.ModelID != s.ModelID || v.Shadow || !v.Known || v.Threshold != first || m.Status().Seen != 1 || !m.Status().ResourceClasses {
		t.Fatal(v)
	}
	action(t, m, "shadow")
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	m.fit(t.Context(), sampleSource(func(context.Context) ([][]string, error) { return nil, errors.New("private-account") }))
	after, err := os.ReadFile(path)
	if err != nil || m.Status().ModelID != s.ModelID || !bytes.Equal(original, after) || m.Status().Error == "" || strings.Contains(m.Status().Error, "private-account") || !m.Predict(history, target).Known {
		t.Fatal("failed training corrupted the current model or disclosed details")
	}
	action(t, m, "disable")
	m = openSite(t, dir)
	if m.Tracking() || m.Status().ModelID != s.ModelID || m.Predict(history, target).ModelID != "" || m.Predict(history, target).Known {
		t.Fatal("paused model still scoring")
	}
	action(t, m, "enable")
	if m.Status().ModelID != s.ModelID || !m.Predict(history, target).Shadow || m.Action("delete", m.Status().Version) == nil {
		t.Fatal("unsafe reactivation or deletion")
	}
	action(t, m, "disable")
	action(t, m, "delete")
	m = openSite(t, dir)
	if m.Status().Report != nil || m.Status().ModelID != "" || m.model != nil || m.Tracking() {
		t.Fatal("deleted model retained")
	}
	if err := os.WriteFile(path, bytes.Replace(original, []byte(`"shadow"`), []byte(`"active"`), 1), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir); !errors.Is(err, errState) {
		t.Fatal("changed operating mode loaded from corrupt state")
	}
}

func TestSchedulerSerializesAndCancels(t *testing.T) {
	m := openSite(t, t.TempDir())
	started := make(chan struct{})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		m.Run(ctx, sampleSource(func(ctx context.Context) ([][]string, error) {
			close(started)
			<-ctx.Done()
			return nil, ctx.Err()
		}))
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("no automatic attempt")
	}
	s := m.Status()
	if !s.Busy || m.Action("train", s.Version) == nil || m.Predict(nil, "ssh.login.ok").Known {
		t.Fatal("concurrent job or stale score")
	}
	cancel()
	select {
	case <-finished:
	case <-time.After(5 * time.Second):
		t.Fatal("worker did not stop")
	}
	if m.Status().Busy || m.Status().Report != nil {
		t.Fatal("cancelled work published")
	}
}

func TestInvalidStateFailsClosed(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "site-model.json")
	for _, body := range []string{"", `{"mode":"active"}`, `{"mode":"disabled","mode":"active"}`, `{"mode":"shadow","model":{}}`} {
		if err := os.WriteFile(p, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		if m, err := Open(dir); !errors.Is(err, errState) || m != nil {
			t.Fatal("malformed local state accepted")
		}
	}
}

func TestModelIDPersistsForLegacySnapshotUntilNewFit(t *testing.T) {
	dir := t.TempDir()
	m := openSite(t, dir)
	m.fit(t.Context(), sampleSource(samples))
	path := filepath.Join(dir, "site-model.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var saved snapshot
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	write := func(id string) {
		t.Helper()
		saved.ModelID = id
		sum, err := saved.digest()
		if err != nil {
			t.Fatal(err)
		}
		saved.Checksum = sum
		raw, err := json.Marshal(saved)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("not-a-model-id")
	if _, err := Open(dir); !errors.Is(err, errState) {
		t.Fatal("invalid ID accepted", err)
	}
	write("")
	m = openSite(t, dir)
	id := m.Status().ModelID
	if id == "" || openSite(t, dir).Status().ModelID != id {
		t.Fatal("legacy upgrade changed model identity on restart")
	}
	action(t, m, "activate")
	m = openSite(t, dir)
	if m.Status().ModelID != id {
		t.Fatal("activation changed model identity")
	}
	action(t, m, "shadow")
	m.fit(t.Context(), sampleSource(samples))
	if next := m.Status(); next.ModelID == id || next.ModelID == "" || openSite(t, dir).Status().ModelID != next.ModelID {
		t.Fatalf("new fit did not receive a distinct persistent ID: %+v", next)
	}
}

func TestSiteExplanationUsesScoredSuffix(t *testing.T) {
	m := openSite(t, t.TempDir())
	m.fit(t.Context(), sampleSource(samples))
	history := []string{"rdp.login.ok", "ssh.login.failed", "keycloak.login.ok"}
	v, sequence := m.PredictSite(history, "javascript.dashboard_open.ok")
	if !v.Known || strings.Join(sequence, " ") != "keycloak.login.ok javascript.dashboard_open.ok" {
		t.Fatal(v, sequence)
	}
	v, sequence = m.PredictSite(history[:2], "keycloak.login.ok")
	if v.Known || len(sequence) != 1 || sequence[0] != "keycloak.login.ok" {
		t.Fatal(v, sequence)
	}
}

func TestCollectionCountsLimitedCopiesAndDistinctWorkflows(t *testing.T) {
	m := openSite(t, t.TempDir())
	m.fit(t.Context(), sampleSource(func(context.Context) ([][]string, error) {
		rows := make([][]string, 50)
		for i := range rows {
			rows[i] = []string{"ssh.login.ok", "portal.open.ok"}
		}
		return rows, nil
	}))
	s := m.Status()
	if s.Mode != "collecting" || s.Available != 32 || s.Patterns != 1 || s.Report != nil || s.Error == "" {
		t.Fatalf("repeated sessions give a misleading progress count: %+v", s)
	}
}
