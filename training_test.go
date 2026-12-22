// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"feuerwache.local/monitor/internal/monitor"
	"feuerwache.local/monitor/internal/transformer"
)

func TestTrainExamples(t *testing.T) {
	dst := filepath.Join(t.TempDir(), "state", "test.json")
	args := []string{"-data", "examples/transformer/train.txt", "-out", dst, "-eval", "examples/transformer/eval.txt"}
	var output bytes.Buffer
	if err := train(context.Background(), args, &output); err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{"20 Epochen", "Seed 42", "Kreuzentropie", "Transformer (normal)", "Transformer (unusual)", "Häufigkeitsmodell (normal)", "Häufigkeitsmodell (unusual)", "ohne Bewertung", dst} {
		if !strings.Contains(output.String(), part) {
			t.Fatalf("missing %q in %s", part, output.String())
		}
	}
	info, err := os.Stat(dst)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
		t.Fatalf("unprotected weights: %s", info.Mode())
	}
	m, err := loadModel(dst)
	if err != nil {
		t.Fatal(err)
	}
	if p, ok := m.Score([]string{"keycloak.login.ok"}, "java.roster_export.ok"); !ok || p >= monitor.UnusualThreshold {
		t.Fatalf("expected unusual direct export, got %v, %v", p, ok)
	}
	before, err := os.ReadFile(dst)
	if err != nil {
		t.Fatal(err)
	}
	if err := train(context.Background(), append(args, "-seed", "999"), io.Discard); err == nil {
		t.Fatal("allowed retraining into an existing file")
	}
	if err := saveModel(dst, m); !errors.Is(err, os.ErrExist) {
		t.Fatalf("exclusive output: %v", err)
	}
	if after, err := os.ReadFile(dst); err != nil || !bytes.Equal(before, after) {
		t.Fatal("existing model changed")
	}
}

func TestTrainRefusesInvalidEvaluation(t *testing.T) {
	dir := t.TempDir()
	data, eval, dest := filepath.Join(dir, "train.txt"), filepath.Join(dir, "eval.txt"), filepath.Join(dir, "model.json")
	if err := os.WriteFile(data, []byte("ssh.login.failed ssh.login.ok\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, row := range []string{"", "wrong ssh.login.ok ssh.login.failed", "normal ssh.login.failed", "normal ssh.login.failed bad", "unusual ssh.login.ok  ssh.login.failed", "normal " + strings.Repeat("ssh.login.failed ", transformer.Window+1) + "ssh.login.ok", "normal ssh.login.failed ssh.login.ok\nunusual ssh.login.failed ssh.login.ok"} {
		if err := os.WriteFile(eval, []byte(row), 0600); err != nil {
			t.Fatal(err)
		}
		if err := train(context.Background(), []string{"-data", data, "-eval", eval, "-out", dest, "-epochs", "1"}, io.Discard); err == nil {
			t.Errorf("accepted malformed test %q", row)
		}
		if _, err := os.Stat(dest); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("left a file despite invalid input: %v", err)
		}
	}
}

func TestTrainFlags(t *testing.T) {
	for _, args := range [][]string{nil, {"-data", "examples/sequences.txt", "unexpected"}, {"-seed", "invalid"}, {"-data", "examples/sequences.txt", "-out", ""}} {
		if err := train(context.Background(), args, io.Discard); err == nil {
			t.Errorf("accepted %q", args)
		}
	}
	var out bytes.Buffer
	if err := train(context.Background(), []string{"-h"}, &out); !errors.Is(err, flag.ErrHelp) || !strings.Contains(out.String(), "state/transformer.json") {
		t.Fatalf("help: %s %v", out.String(), err)
	}
}

type evaluationProbe struct{}

func (evaluationProbe) ContextSize() int { return transformer.Window }
func (evaluationProbe) Name() string     { return "Prüfung" }
func (evaluationProbe) Score(history []string, next string) (float64, bool) {
	if len(history) != 2 || history[1] != "php.roster_read.ok" {
		return 0, false
	}
	switch next {
	case "java.roster_export.ok":
		return monitor.UnusualThreshold, true
	case "java.vehicle_export.ok":
		return monitor.UnusualThreshold / 2, true
	}
	return 0, false
}

func TestEvaluationOnlyScoresLastTokenAndCountsAbstentions(t *testing.T) {
	var report strings.Builder
	const tests = "normal keycloak.login.ok php.roster_read.ok java.roster_export.ok\nunusual keycloak.login.ok php.roster_read.ok java.vehicle_export.ok\nunusual keycloak.login.ok php.roster_read.ok other.export.ok\n"
	if err := evaluate(context.Background(), strings.NewReader(tests), [2]monitor.Scorer{evaluationProbe{}, evaluationProbe{}}, &report); err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{"(normal)  0 auffällig, 1 unauffällig, 0 ohne Bewertung", "(unusual)  1 auffällig, 0 unauffällig, 1 ohne Bewertung"} {
		if strings.Count(report.String(), part) != 2 {
			t.Fatalf("unexpected report %s", report.String())
		}
	}
}

func TestLocalExtension(t *testing.T) {
	dest := filepath.Join(t.TempDir(), "custom.json")
	var out bytes.Buffer
	if err := train(context.Background(), []string{"-data", "examples/transformer/train.txt", "-extra", "examples/transformer/extra.txt", "-eval", "examples/transformer/extra-check.txt", "-epochs", "1", "-out", dest}, &out); err != nil {
		t.Fatal(err)
	}
	model, err := loadModel(dest)
	if err != nil {
		t.Fatal(err)
	}
	for _, pair := range [][2]string{{"mqtt.connect.ok", "mqtt.publish.ok"}, {"kubernetes.get.ok", "kubernetes.patch.ok"}, {"keycloak.login.ok", "javascript.dashboard_open.ok"}} {
		if _, ok := model.Score([]string{pair[0]}, pair[1]); !ok {
			t.Errorf("missing vocabulary for %v", pair)
		}
	}
}
