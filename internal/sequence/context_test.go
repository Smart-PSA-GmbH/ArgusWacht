// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package sequence

import (
	"fmt"
	"io"
	"math"
	"strings"
	"testing"
)

func TestThreeLabelsAndBackoff(t *testing.T) {
	input := strings.Repeat("a b c d\n", 5) +
		strings.Repeat("e b c f\n", 5) +
		strings.Repeat("g b c f\n", 4) + "a g c f\n"
	m, err := Train(strings.NewReader(input))
	if err != nil {
		t.Fatal(err)
	}
	if m.ContextSize() != 3 {
		t.Fatalf("context = %d", m.ContextSize())
	}
	const prior = 1.0 / 7
	for _, tc := range []struct {
		context string
		want    float64
	}{
		{"a b c", (5 + prior) / 6},
		{"e b c", prior / 6},
		{"unknown a b c", (5 + prior) / 6}, // only the three newest labels count
		{"g b c", (5 + prior) / 15},        // four observations, use b c
		{"a g c", (5 + prior) / 16},        // one observation of g c, use c
	} {
		key := strings.Fields(tc.context)
		if got, ok := m.Score(key, "d"); !ok || math.Abs(got-tc.want) > 1e-12 {
			t.Errorf("%s -> d = (%v, %v), want %v", tc.context, got, ok, tc.want)
		}
		var total float64
		for _, label := range strings.Fields("a b c d e f g") {
			p, ok := m.Score(key, label)
			if !ok || p <= 0 || p > 1 {
				t.Fatalf("invalid probability %v for %s", p, label)
			}
			total += p
		}
		if math.Abs(total-1) > 1e-12 {
			t.Errorf("sum = %v for %s", total, tc.context)
		}
	}
	for _, history := range []string{"unknown b c", "a unknown c", "a b unknown"} {
		if p, ok := m.Score(strings.Fields(history), "d"); ok || p != 0 {
			t.Errorf("scored unknown context %s: %v, %v", history, p, ok)
		}
	}
}

func TestTrainingLimits(t *testing.T) {
	reject := func(data, reason string) {
		t.Helper()
		if m, err := Train(strings.NewReader(data)); m != nil || err == nil || !strings.Contains(err.Error(), reason) {
			t.Fatalf("expected rejection for %s, got %v", reason, err)
		}
	}
	if _, err := Train(strings.NewReader(strings.Repeat("a ", maxEvents-1) + "b")); err != nil {
		t.Fatal(err)
	}
	reject(strings.Repeat("a ", maxEvents)+"b", "Ereignisse")
	reject(strings.Repeat("a b\n", maxSequences+1), "Trainingssequenzen")
	var corpus strings.Builder
	for i := range maxVocabulary {
		fmt.Fprintf(&corpus, "a %d\n", i)
	}
	reject(corpus.String(), "verschiedene Ereignisse")
	corpus.Reset()
	// Each (i,j) contributes five distinct transitions in a b i j c
	// while the number of labels and independent rows remains valid.
	for i := range maxTransitions/5 + 1 {
		fmt.Fprintf(&corpus, "a b %d %d c\n", i/512, i%512)
	}
	reject(corpus.String(), "verschiedene Übergänge")
}

func TestTrainingByteLimit(t *testing.T) {
	if testing.Short() {
		t.Skip("large padded corpus")
	}
	line := "a b" + strings.Repeat(" ", 1020) + "\n"
	input := strings.Repeat(line, maxDataBytes/len(line))
	if _, err := Train(strings.NewReader(input)); err != nil {
		t.Fatal(err)
	}
	if m, err := Train(io.MultiReader(strings.NewReader(input), strings.NewReader("\n"))); m != nil || err == nil || !strings.Contains(err.Error(), "32 MiB") {
		t.Fatalf("byte limit: %v", err)
	}
}
