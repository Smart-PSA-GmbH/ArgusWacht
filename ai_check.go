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
	stability := f.Bool("stability", false, "20 zusätzliche Aufteilungen mit dem Häufigkeitsmodell vergleichen")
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
	fmt.Fprintf(out, "Training %d Sitzungen · Epochenwahl %d · Kalibrierung %d · Abschlussprüfung %d\n", r.Training, r.Selection, r.Calibration, r.Validation)
	fmt.Fprintf(out, "%d Ereignistypen · %d trainierbare Parameter · %d Epochen\n", r.Vocabulary, r.Parameters, r.Epochs)
	fmt.Fprintf(out, "Trainingsverlust %.3f → %.3f · Prüfverlust %.3f (ohne Kontext %.3f, mit einem Vorgänger %.3f) · Schwelle %.3f %%\n", r.Before, r.After, r.ValidationLoss, r.BaselineLoss, r.TransitionLoss, 100*r.Threshold)
	fmt.Fprintf(out, "Kalibrierung · %d verschiedene Übergänge mit Vorgeschichte aus %d bewerteten Schritten\n", r.CalibrationUnique, r.CalibrationKnown)
	fmt.Fprintf(out, "Abschlussprüfung auf normalen Übergängen · %d bewertet · %d auffällig · %d ohne Bewertung\n", r.Known, r.Flagged, r.Unseen)
	fmt.Fprintf(out, "Davon %d verschiedene Übergänge mit Vorgeschichte · %d kamen in keiner der drei vorherigen Gruppen vor\n", r.ValidationUnique, r.ValidationNovel)
	var detailOutput io.Writer
	if *details {
		detailOutput = out
	}
	result, err := scoreChallenge(ctx, m, r.Threshold, detailOutput)
	if err != nil {
		return err
	}
	fmt.Fprintln(out, "Getrennte Prüffälle · jeweils nur die letzte Aktion")
	for i, label := range []string{"Normal", "Ungewöhnlich", "Unbekannt"} {
		c := result.total[i]
		fmt.Fprintf(out, "%s · %d auffällig · %d unauffällig · %d ohne Bewertung\n", label, c.flagged, c.ordinary, c.skipped)
	}
	fmt.Fprintf(out, "Bei %d der 24 Fälle mit normaler Schlussaktion war zuvor mindestens eine Aktion auffällig. Für diese Zwischenschritte fehlt ein Prüfurteil.\n", result.previous)
	if *stability {
		if err := checkStability(ctx, out); err != nil {
			return err
		}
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

type challengeResult struct {
	total    [3]classification
	previous int
}

type challengeModel interface {
	Score([]string, string) (float64, bool)
}

func scoreChallenge(ctx context.Context, m challengeModel, threshold float64, details io.Writer) (challengeResult, error) {
	var result challengeResult
	for i, row := range strings.Split(strings.TrimSpace(siteTests), "\n") {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		parts := strings.Fields(row)
		if len(parts) < 3 || len(parts) > transformer.Window+2 {
			return result, fmt.Errorf("ungültiger Prüffall %d", i+1)
		}
		var group int
		switch parts[0] {
		case "normal":
		case "unusual":
			group = 1
		case "unknown":
			group = 2
		default:
			return result, fmt.Errorf("ungültige Kennzeichnung in Prüffall %d", i+1)
		}
		last := len(parts) - 1
		history, next := parts[1:last], parts[last]
		var p float64
		var ok bool
		var likely []transformer.Alternative
		if neural, isNeural := m.(*transformer.Model); details != nil && isNeural {
			p, ok, likely = neural.Predict(history, next)
		} else {
			p, ok = m.Score(history, next)
		}
		if group == 0 {
			for j := 1; j < len(history); j++ {
				if score, known := m.Score(history[:j], history[j]); known && score < threshold {
					result.previous++
					break
				}
			}
		}
		switch {
		case !ok:
			result.total[group].skipped++
		case p < threshold:
			result.total[group].flagged++
		default:
			result.total[group].ordinary++
		}
		if details != nil {
			fmt.Fprintf(details, "%02d %-8s %s", i+1, parts[0], parts[last])
			if !ok {
				fmt.Fprintln(details, " · ohne Bewertung")
				continue
			}
			label := "unauffällig"
			if p < threshold {
				label = "auffällig"
			}
			fmt.Fprintf(details, " · %.3f %% · %s", p*100, label)
			if len(likely) > 0 {
				fmt.Fprintf(details, " · erwartet %s (%.2f %%)", likely[0].Token, 100*likely[0].Probability)
			}
			fmt.Fprintln(details)
		}
	}

	return result, nil
}
