// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package main

import (
	"bytes"
	"context"
	_ "embed"
	"errors"
	"flag"
	"fmt"
	"io"
	"math/rand"
	"strings"

	"feuerwache.local/monitor/internal/transformer"
)

//go:embed examples/transformer/extra.txt
var extraSequences []byte

//go:embed examples/transformer/site-test.txt
var siteTests string

// Only synthetic successful sessions enter the exercise. Mix the two input
// files before the temporal split so it cannot split on the file boundary.
func aiExamples() [][]string {
	var sessions [][]string
	for _, file := range [][]byte{demoSequences, extraSequences} {
		for row := range strings.Lines(string(file)) {
			if row = strings.TrimSpace(row); row != "" && !strings.Contains(row, ".failed") {
				sessions = append(sessions, strings.Fields(row))
			}
		}
	}
	rng := rand.New(rand.NewSource(42))
	rng.Shuffle(len(sessions), func(i, j int) { sessions[i], sessions[j] = sessions[j], sessions[i] })
	return sessions
}

func checkAI(ctx context.Context, args []string, out io.Writer) error {
	f := flag.NewFlagSet("ai-check", flag.ContinueOnError)
	f.SetOutput(out)
	details := f.Bool("details", false, "Modellurteil und wahrscheinlichste Folgeaktion je Prüffall anzeigen")
	dest := f.String("out", "", "Synthetische Beispielgewichte als neue JSON-Datei speichern")
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() != 0 {
		return errors.New("ai-check erwartet keine Dateiangaben")
	}
	fmt.Fprintln(out, "ArgusWacht · lokaler KI-Test mit synthetischen Daten, ohne Versand")
	m, r, err := transformer.TrainSite(ctx, aiExamples())
	if err != nil {
		return err
	}
	// Include serialization and reload in the offline check.
	var buf bytes.Buffer
	if err = m.Save(&buf); err != nil {
		return err
	}
	m, err = transformer.Load(&buf)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "Training %d Sitzungen · Validierung %d · %d Ereignistypen · %d Parameter · %d Epochen\n", r.Training, r.Validation, r.Vocabulary, r.Parameters, r.Epochs)
	fmt.Fprintf(out, "Trainingsverlust %.3f → %.3f · Validierungsverlust %.3f · Schwelle %.3f %%\n", r.Before, r.After, r.ValidationLoss, 100*r.Threshold)
	fmt.Fprintf(out, "Validierung auf normalen Übergängen · %d bewertet · %d auffällig · %d ohne Bewertung\n", r.Known, r.Flagged, r.Unseen)
	var total [3]classification
	for i, row := range strings.Split(strings.TrimSpace(siteTests), "\n") {
		if err := ctx.Err(); err != nil {
			return err
		}
		parts := strings.Fields(row)
		if len(parts) < 3 || len(parts) > transformer.Window+2 {
			return fmt.Errorf("ungültiger Prüffall %d", i+1)
		}
		var group int
		switch parts[0] {
		case "normal":
		case "unusual":
			group = 1
		case "unknown":
			group = 2
		default:
			return fmt.Errorf("ungültige Kennzeichnung in Prüffall %d", i+1)
		}
		last := len(parts) - 1
		p, ok, likely := m.Predict(parts[1:last], parts[last])
		switch {
		case !ok:
			total[group].skipped++
		case p < r.Threshold:
			total[group].flagged++
		default:
			total[group].ordinary++
		}
		if *details {
			fmt.Fprintf(out, "%02d %-8s %s", i+1, parts[0], parts[last])
			if !ok {
				fmt.Fprintln(out, " · ohne Bewertung")
				continue
			}
			label := "unauffällig"
			if p < r.Threshold {
				label = "auffällig"
			}
			fmt.Fprintf(out, " · %.3f %% · %s · erwartet %s (%.2f %%)\n", p*100, label, likely[0].Token, 100*likely[0].Probability)
		}
	}
	fmt.Fprintln(out, "Getrennte Prüffälle · jeweils nur die letzte Aktion")
	for i, label := range []string{"Normal", "Ungewöhnlich", "Unbekannt"} {
		c := total[i]
		fmt.Fprintf(out, "%s · %d auffällig · %d unauffällig · %d ohne Bewertung\n", label, c.flagged, c.ordinary, c.skipped)
	}
	fmt.Fprintln(out, "Die Werte beschreiben Folgeaktionen im Beispiel. Sie erlauben keine Aussage zur Erkennungsrate im Produktivbetrieb.")
	if *dest != "" {
		if err := saveModel(*dest, m); err != nil {
			return err
		}
		fmt.Fprintln(out, "Synthetische Modellgewichte gespeichert. Die Kalibrierung des Tests ist getrennt von den Gewichten.")
	}
	return nil
}
