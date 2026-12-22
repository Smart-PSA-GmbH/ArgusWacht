// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package sequence

import (
	"math"
	"strings"
	"testing"
)

func TestContextAndSmoothing(t *testing.T) {
	input := strings.Repeat("keycloak.login.ok php.roster.view.ok php.logout.ok\n", 5) +
		strings.Repeat("keycloak.mfa.ok php.roster.view.ok php.roster.export.ok\n", 5)
	m, err := Train(strings.NewReader(input))
	if err != nil {
		t.Fatal(err)
	}
	const view, export = "php.roster.view.ok", "php.roster.export.ok"
	for _, tc := range []struct {
		history []string
		want    float64
	}{
		{[]string{"keycloak.login.ok", view}, 0.2 / 6},
		{[]string{"keycloak.mfa.ok", view}, 5.2 / 6},
		{[]string{view}, 5.2 / 11},
		{[]string{"keycloak.login.ok", "keycloak.mfa.ok", view}, 5.2 / 6},
	} {
		got, ok := m.Score(tc.history, export)
		if !ok || math.Abs(got-tc.want) > 1e-12 {
			t.Errorf("given %v got (%v, %v), want %v", tc.history, got, ok, tc.want)
		}
	}
	var total float64
	for _, next := range []string{"keycloak.login.ok", "keycloak.mfa.ok", "php.logout.ok", view, export} {
		p, ok := m.Score([]string{view}, next)
		if !ok || p <= 0 || p > 1 {
			t.Fatalf("probability for %s: %v, %v", next, p, ok)
		}
		total += p
	}
	if math.Abs(total-1) > 1e-12 {
		t.Errorf("sum = %v", total)
	}
}

func TestInsufficientEvidence(t *testing.T) {
	input := strings.Repeat("a b c\n", 4) + "d b c\n"
	m, err := Train(strings.NewReader(input))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		history []string
		next    string
	}{
		{nil, "b"},
		{[]string{"a"}, "b"}, // Only four transitions.
		{[]string{"c"}, "a"}, // No transitions across independent sessions.
		{[]string{"b"}, "unseen"},
		{[]string{"unseen"}, "b"},
		{[]string{"unseen", "b"}, "c"},
	} {
		if p, ok := m.Score(tc.history, tc.next); ok || p != 0 {
			t.Errorf("unexpected score for %+v: %v, %v", tc, p, ok)
		}
	}
	// The pair is rare, but the single previous event has enough support.
	if p, ok := m.Score([]string{"a", "b"}, "c"); !ok || p != 5.25/6 {
		t.Errorf("fallback got %v, %v", p, ok)
	}
}

func TestTrainingInput(t *testing.T) {
	for _, input := range []string{
		"", "   \n", "a", "a b\nc", "a secret@mail", "a SECRET", "a b\tc",
		"a " + strings.Repeat("x", 161), strings.Repeat("a ", 40000),
	} {
		m, err := Train(strings.NewReader(input))
		if err == nil || m != nil || strings.Contains(err.Error(), "secret") {
			t.Errorf("invalid input of length %d: %v", len(input), err)
		}
	}
	if _, err := Train(nil); err == nil {
		t.Error("nil reader accepted")
	}
	if _, err := Train(strings.NewReader("\n  keycloak.2-fa_ok  " + strings.Repeat("x", 160) + "\r\n")); err != nil {
		t.Fatal(err)
	}
}
