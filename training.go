// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"feuerwache.local/monitor/internal/monitor"
	"feuerwache.local/monitor/internal/sequence"
	"feuerwache.local/monitor/internal/transformer"
)

func train(ctx context.Context, args []string, out io.Writer) error {
	f := flag.NewFlagSet("train", flag.ContinueOnError)
	f.SetOutput(out)
	f.Usage = func() {
		fmt.Fprintln(out, "Aufruf: monitor train -data DATEI [Optionen]")
		f.PrintDefaults()
	}
	data := f.String("data", "", "Normale Ereignisfolgen, eine Sitzung je Zeile")
	extra := f.String("extra", "", "Zusätzliche lokale Normalabläufe, eine Sitzung je Zeile")
	dest := f.String("out", "state/transformer.json", "Neue Datei für das trainierte Modell")
	epochs := f.Int("epochs", 20, "Anzahl der Trainingsdurchläufe")
	seed := f.Int64("seed", 42, "Startwert für Gewichte und Reihenfolge")
	eval := f.String("eval", "", "Optionale Testfälle mit normal oder unusual vor jeder Folge")
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() != 0 {
		return errors.New("unerwartete Argumente")
	}
	if *data == "" {
		return errors.New("Trainingsdatei mit -data angeben")
	}
	if *dest == "" {
		return errors.New("Zieldatei mit -out angeben")
	}
	if _, err := os.Lstat(*dest); err == nil {
		return fmt.Errorf("Zieldatei %q existiert bereits, mit -out einen neuen Namen wählen", *dest)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	file, err := os.Open(*data)
	if err != nil {
		return err
	}
	defer file.Close()
	// Reuse exactly the bytes seen by Train for the comparison, even if the
	// source changes before evaluation. Train bounds how much can be read.
	var corpus bytes.Buffer
	var input io.Reader = file
	if *extra != "" {
		local, err := os.Open(*extra)
		if err != nil {
			return err
		}
		defer local.Close()
		input = io.MultiReader(file, strings.NewReader("\n"), local)
	}
	if *eval != "" {
		input = io.TeeReader(input, &corpus)
	}
	m, stats, err := transformer.Train(ctx, input, *epochs, *seed)
	if err != nil {
		return err
	}

	var report strings.Builder
	fmt.Fprintf(&report, "%s (%d Epochen, Seed %d)\n", m.Name(), *epochs, *seed)
	fmt.Fprintf(&report, "%d Sequenzen, %d Ereignisse, %d Ereignistypen, %d Parameter\n", stats.Sequences, stats.Tokens, stats.Vocabulary, stats.Parameters)
	fmt.Fprintf(&report, "Mittlere Kreuzentropie je Vorhersage im Training von %.4f auf %.4f Nats\n", stats.Before, stats.After)
	if *eval != "" {
		baseline, err := sequence.Train(&corpus)
		if err != nil {
			return err
		}
		tests, err := os.Open(*eval)
		if err != nil {
			return err
		}
		defer tests.Close()
		if err := evaluate(ctx, tests, [2]monitor.Scorer{m, baseline}, &report); err != nil {
			return err
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := saveModel(*dest, m); err != nil {
		return err
	}
	fmt.Fprintf(&report, "Modell gespeichert unter %s\n", *dest)
	_, err = io.WriteString(out, report.String())
	return err
}

func saveModel(path string, m *transformer.Model) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	err = m.Save(f)
	if err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return errors.Join(err, os.Remove(path))
	}
	return nil
}

func loadModel(path string) (*transformer.Model, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return transformer.Load(file)
}

type classification struct {
	flagged, ordinary, skipped int
}

func (c *classification) add(p float64, known bool) {
	switch {
	case !known:
		c.skipped++
	case p < monitor.UnusualThreshold:
		c.flagged++
	default:
		c.ordinary++
	}
}

func evaluate(ctx context.Context, r io.Reader, models [2]monitor.Scorer, report *strings.Builder) error {
	input := &io.LimitedReader{R: r, N: transformer.MaxDataBytes + 1}
	scanner := bufio.NewScanner(input)
	scanner.Buffer(make([]byte, 4096), 4096)
	seen := make(map[string]bool)
	results := map[string]*[3]classification{"normal": {}, "unusual": {}}
	var disagreement, single int
	for line := 1; scanner.Scan(); line++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		if line > transformer.MaxSequences {
			return errors.New("zu viele Testfälle")
		}
		label, row, _ := strings.Cut(scanner.Text(), " ")
		tokens := strings.Split(row, " ")
		if results[label] == nil || len(tokens) < 2 || len(tokens) > transformer.Window+1 {
			return fmt.Errorf("Testzeile %d benötigt normal oder unusual und 2 bis %d Ereignisse", line, transformer.Window+1)
		}
		for _, token := range tokens {
			if !transformer.ValidToken(token) {
				return fmt.Errorf("ungültiges Ereignis in Testzeile %d", line)
			}
		}
		if seen[row] {
			return fmt.Errorf("wiederholte Ereignisfolge in Testzeile %d", line)
		}
		seen[row] = true
		history, next := tokens[:len(tokens)-1], tokens[len(tokens)-1]
		predictions, joint, known := monitor.Compare(models, history, next)
		for i, v := range predictions {
			results[label][i].add(v.Probability, v.Known)
		}
		results[label][2].add(joint, known)
		if predictions[0].Known != predictions[1].Known {
			single++
		} else if predictions[0].Unusual != predictions[1].Unusual {
			disagreement++
		}
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("Testdaten konnten nicht gelesen werden: %w", err)
	}
	if input.N == 0 {
		return errors.New("Testdaten überschreiten 32 MiB")
	}
	if len(seen) == 0 {
		return errors.New("Testdatei enthält keine Fälle")
	}
	fmt.Fprintf(report, "Auswertung des letzten Ereignisses je Testfall (auffällig bei p < %.0f %%)\n", monitor.UnusualThreshold*100)
	for i, name := range []string{models[0].Name(), models[1].Name(), "Hybrid"} {
		for _, label := range []string{"normal", "unusual"} {
			c := results[label][i]
			if c != (classification{}) {
				fmt.Fprintf(report, "%s (%s)  %d auffällig, %d unauffällig, %d ohne Bewertung\n", name, label, c.flagged, c.ordinary, c.skipped)
			}
		}
	}
	fmt.Fprintf(report, "Modellvergleich · unterschiedliche Urteile %d · nur ein Modellwert %d\n", disagreement, single)
	return nil
}
