// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"slices"
	"strings"

	"feuerwache.local/monitor/internal/monitor"
	"feuerwache.local/monitor/internal/sequence"
	"feuerwache.local/monitor/internal/transformer"
)

// Both predictors receive the same training rows. The example corpus has
// no duplicate workflows, so the first split is a contiguous prefix.
func checkStability(ctx context.Context, out io.Writer) error {
	input := aiExamples()
	distinct := map[string]bool{}
	for _, row := range input {
		distinct[strings.Join(row, " ")] = true
	}
	if len(distinct) != len(input) {
		return errors.New("Vergleich benötigt eindeutige synthetische Sitzungen")
	}
	fmt.Fprintln(out, "20 Aufteilungen derselben Beispiele · Der angezeigte Seed bestimmt die Aufteilung. Der Startwert für die Gewichte bleibt 42.")
	fmt.Fprintf(out, "Schwellen · Transformer je Aufteilung kalibriert · Häufigkeitsmodell fest bei %.2f %%\n", monitor.UnusualThreshold*100)
	fmt.Fprintln(out, "Je Verfahren · Treffer von 24 / Fehlmarkierungen von 24 / ohne Urteil bei 48 bekannten Fällen / fälschlich bewertet bei 6 unbekannten Fällen")
	var neural, frequency stabilityStats
	for seed := range 20 {
		rows := slices.Clone(input)
		rand.New(rand.NewSource(int64(seed))).Shuffle(len(rows), func(i, j int) { rows[i], rows[j] = rows[j], rows[i] })
		model, report, err := transformer.TrainSite(ctx, rows)
		if err != nil {
			return fmt.Errorf("Aufteilung %d abgelehnt: %w", seed, err)
		}
		var corpus strings.Builder
		for _, row := range rows[:report.Training] {
			fmt.Fprintln(&corpus, strings.Join(row, " "))
		}
		base, err := sequence.Train(strings.NewReader(corpus.String()))
		if err != nil {
			return err
		}
		score, err := scoreChallenge(ctx, model, report.Threshold, nil)
		if err != nil {
			return err
		}
		reference, err := scoreChallenge(ctx, base, monitor.UnusualThreshold, nil)
		if err != nil {
			return err
		}
		neural.add(score)
		frequency.add(reference)
		fmt.Fprintf(out, "Seed %02d · Transformer (Schwelle %.4f %%) %s · Häufigkeitsmodell %s\n", seed, report.Threshold*100, score.summary(), reference.summary())
	}
	slices.Sort(neural.hits)
	slices.Sort(frequency.hits)
	neural.write(out, "Transformer")
	frequency.write(out, "Häufigkeitsmodell")
	// Regression limits for this fixed synthetic test only.
	if neural.hits[0] < 16 || median(neural.hits) < 18 || neural.maxFalse > 2 || neural.maxSkipped > 0 || neural.unknownScored > 0 {
		return errors.New("Stabilitätsprüfung der synthetischen Fälle fehlgeschlagen")
	}
	return nil
}

type stabilityStats struct {
	hits                                            []int
	maxFalse, maxSkipped, maxUnknown, unknownScored int
}

func (s *stabilityStats) add(r challengeResult) {
	s.hits = append(s.hits, r.total[1].flagged)
	s.maxFalse = max(s.maxFalse, r.total[0].flagged)
	s.maxSkipped = max(s.maxSkipped, r.knownSkipped())
	s.maxUnknown = max(s.maxUnknown, r.unknownScored())
	s.unknownScored += r.unknownScored()
}

func (s stabilityStats) write(out io.Writer, name string) {
	fmt.Fprintf(out, "%s · Treffer von 24 · Minimum %d · Median %.1f · Maximum %d\n",
		name, s.hits[0], median(s.hits), s.hits[len(s.hits)-1])
	fmt.Fprintf(out, "  Fehlmarkierungen maximal %d von 24 · Ohne Urteil bei bekannten Fällen maximal %d von 48\n",
		s.maxFalse, s.maxSkipped)
	fmt.Fprintf(out, "  Unbekannte Fälle fälschlich bewertet · maximal %d von 6 je Lauf · insgesamt %d von %d Prüfungen\n",
		s.maxUnknown, s.unknownScored, 6*len(s.hits))
}

func (r challengeResult) knownSkipped() int {
	return r.total[0].skipped + r.total[1].skipped
}

func (r challengeResult) unknownScored() int {
	return r.total[2].flagged + r.total[2].ordinary
}

func (r challengeResult) summary() string {
	return fmt.Sprintf("%d/%d/%d/%d", r.total[1].flagged, r.total[0].flagged, r.knownSkipped(), r.unknownScored())
}

func median(sorted []int) float64 {
	return float64(sorted[(len(sorted)-1)/2]+sorted[len(sorted)/2]) / 2
}
