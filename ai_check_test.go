// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"feuerwache.local/monitor/internal/transformer"
)

func TestSiteChallengeIsolation(t *testing.T) {
	rows := aiExamples()
	vocab := map[string]bool{}
	for _, r := range rows {
		for _, token := range r {
			vocab[token] = true
		}
	}
	seen := map[string]bool{}
	var pending string
	for i, row := range strings.Split(strings.TrimSpace(siteTests), "\n") {
		f := strings.Fields(row)
		if len(f) < 3 || len(f) > transformer.Window+2 {
			t.Fatalf("bad test row %d", i+1)
		}
		history := strings.Join(f[1:len(f)-1], " ")
		next := f[len(f)-1]
		for _, token := range f[1:] {
			if !transformer.ValidToken(token) {
				t.Fatalf("bad token on line %d", i+1)
			}
		}
		key := history + " " + next
		if seen[key] || vocab[next] == (f[0] == "unknown") {
			t.Fatalf("duplicate or mislabelled row %d", i+1)
		}
		seen[key] = true
		switch f[0] {
		case "normal":
			pending = history
		case "unusual":
			if history != pending {
				t.Fatalf("different context on line %d", i+1)
			}
			pending = ""
		case "unknown":
		default:
			t.Fatal("bad label")
		}
		for _, s := range rows {
			if strings.Contains(" "+strings.Join(s, " ")+" ", " "+history+" ") {
				t.Fatalf("held-out history on line %d overlaps train/validation", i+1)
			}
		}
	}
	if len(seen) != 54 || pending != "" {
		t.Fatal("challenge incomplete")
	}
}

func TestAICheck(t *testing.T) {
	out := new(bytes.Buffer)
	path := filepath.Join(t.TempDir(), "example.json")
	if err := run(t.Context(), []string{"ai-check", "-details", "-out", path}, out); err != nil {
		t.Fatal(err)
	}
	if _, err := loadModel(path); err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{"Training 81 Sitzungen", "Epochenwahl 11 · Kalibrierung 11 · Abschlussprüfung 11", "Für diese Zwischenschritte fehlt ein Prüfurteil", "Normal · 0 auffällig · 24 unauffällig", "Ungewöhnlich · 21 auffällig · 3 unauffällig", "Unbekannt · 0 auffällig · 0 unauffällig · 6 ohne Bewertung", "erwartet"} {
		if !strings.Contains(out.String(), part) {
			t.Fatalf("unexpected result, missing %q", part)
		}
	}
}
