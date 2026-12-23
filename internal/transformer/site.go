// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package transformer

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"math/rand"
	"slices"
	"strings"
)

var (
	ErrInsufficientSiteData = errors.New("zu wenige unterschiedliche, auswertbare Normalabläufe")
	ErrSiteValidation       = errors.New("Standortmodell besteht die Validierung nicht")
)

const (
	siteSessions   = 2048
	siteCopies     = 32
	siteVocabulary = 128
	sitePatterns   = 12
)

// SiteReport contains aggregates only. Sessions includes the retained copies
// of repeated workflows. Known, Unseen and Flagged count individual transitions
// on validation sessions. Losses are mean next-event cross-entropies in nats.
type SiteReport struct {
	Sessions       int     `json:"sessions"`
	Training       int     `json:"training"`
	Validation     int     `json:"validation"`
	Vocabulary     int     `json:"vocabulary"`
	Parameters     int     `json:"parameters"`
	Epochs         int     `json:"epochs"`
	Known          int     `json:"known"`
	Unseen         int     `json:"unseen"`
	Flagged        int     `json:"flagged"`
	Before         float64 `json:"before"`
	After          float64 `json:"after"`
	ValidationLoss float64 `json:"validation_loss"`
	Threshold      float64 `json:"threshold"`
	// Omit extensions when reading an older checksummed site snapshot.
	Selection         int     `json:"selection,omitempty"`
	Calibration       int     `json:"calibration,omitempty"`
	Patterns          int     `json:"patterns,omitempty"`
	CalibrationKnown  int     `json:"calibration_known,omitempty"`
	CalibrationUnique int     `json:"calibration_unique,omitempty"`
	CalibrationUnseen int     `json:"calibration_unseen,omitempty"`
	ValidationUnique  int     `json:"validation_unique,omitempty"`
	ValidationNovel   int     `json:"validation_novel,omitempty"`
	TransitionLoss    float64 `json:"transition_loss,omitempty"`
	BaselineLoss      float64 `json:"baseline_loss,omitempty"`
}

type siteData struct {
	train, selection, calibration, validation [][]string
	patterns                                  int
}

// Group by first appearance in the recent window. A workflow recurring on
// both sides of the cut must never serve as its own validation example.
func siteSplit(ctx context.Context, sessions [][]string) (siteData, error) {
	type group struct {
		row    []string
		copies int
	}
	var groups []group
	byPattern := make(map[string]int)
	for _, row := range sessions[max(0, len(sessions)-siteSessions):] {
		if err := ctx.Err(); err != nil {
			return siteData{}, err
		}
		if len(row) < 2 || len(row) > Window+1 {
			return siteData{}, fmt.Errorf("%w: ungültige Sitzungslänge", ErrInsufficientSiteData)
		}
		for _, token := range row {
			if !ValidToken(token) || !strings.HasSuffix(token, ".ok") {
				return siteData{}, fmt.Errorf("%w: nur erfolgreiche Ereignistypen zulässig", ErrInsufficientSiteData)
			}
		}
		key := strings.Join(row, " ")
		id, found := byPattern[key]
		if !found {
			id = len(groups)
			byPattern[key] = id
			groups = append(groups, group{row: row})
		}
		if groups[id].copies < siteCopies {
			groups[id].copies++
		}
	}
	split := siteData{patterns: len(groups)}
	hold := max(2, len(groups)/10)
	for i, g := range groups {
		dest := &split.train
		switch {
		case i >= len(groups)-hold:
			dest = &split.validation
		case i >= len(groups)-2*hold:
			dest = &split.calibration
		case i >= len(groups)-3*hold:
			dest = &split.selection
		}
		for range g.copies {
			*dest = append(*dest, g.row)
		}
	}
	if split.patterns < sitePatterns || len(split.train) < 16 || split.report().Sessions < 32 {
		return split, ErrInsufficientSiteData
	}
	return split, nil
}

func (d siteData) report() SiteReport {
	return SiteReport{
		Sessions: len(d.train) + len(d.selection) + len(d.calibration) + len(d.validation),
		Training: len(d.train), Selection: len(d.selection), Calibration: len(d.calibration),
		Validation: len(d.validation), Patterns: d.patterns,
	}
}

// TrainSite fits the site's own weights from successful normal sessions,
// supplied oldest first. Only the selection set participates in early
// stopping. Calibration and final validation each run once on frozen weights.
func TrainSite(ctx context.Context, sessions [][]string) (*Model, SiteReport, error) {
	if err := ctx.Err(); err != nil {
		return nil, SiteReport{}, err
	}
	data, err := siteSplit(ctx, sessions)
	base := data.report()
	train := data.train
	if err != nil {
		return nil, base, err
	}
	const seed = 42
	m := &Model{ids: make(map[string]int)}
	order := make([][]int, len(train))
	digest := sha256.New()
	for i, row := range train {
		if err := ctx.Err(); err != nil {
			return nil, base, err
		}
		order[i] = make([]int, len(row))
		for j, token := range row {
			id, known := m.ids[token]
			if !known {
				id = len(m.tokens)
				if id >= siteVocabulary {
					return nil, base, fmt.Errorf("%w: mehr als %d Ereignistypen", ErrSiteValidation, siteVocabulary)
				}
				token = strings.Clone(token)
				m.tokens = append(m.tokens, token)
				m.ids[token] = id
			}
			order[i][j] = id
		}
		m.training.Tokens += len(row)
		digest.Write([]byte(strings.Join(row, " ") + "\n"))
	}
	if len(m.tokens) < 2 {
		return nil, base, ErrInsufficientSiteData
	}

	m.transitions = transitionPrior(order, len(m.tokens))
	m.weights = initialize(len(m.tokens), seed)
	base.Vocabulary, base.Parameters = len(m.tokens), len(m.weights)
	m.weights = withDistance(m.weights)
	// A site may see the same workflow with a different login prefix.
	// Start positions at zero, including unseen positions, and shrink them
	// after each update to limit memorization of absolute offsets.
	positions := unpack(m.weights, len(m.tokens)).position
	clear(positions)
	grad := make([]float64, base.Parameters)
	base.Before, err = m.accumulate(ctx, order, grad)
	if err != nil {
		return nil, base, err
	}
	optimizer := adam{first: make([]float64, base.Parameters), second: make([]float64, base.Parameters)}
	rng := rand.New(rand.NewSource(seed))
	batches := (len(train) + batchSize - 1) / batchSize
	last := min(32, 768/batches)
	var best []float64
	report := base
	bestLoss := math.Inf(1)
	prior := sitePrior(train)
	for epoch := 1; epoch <= last; epoch++ {
		rng.Shuffle(len(order), func(i, j int) { order[i], order[j] = order[j], order[i] })
		for batch := range slices.Chunk(order, batchSize) {
			if _, err := m.accumulate(ctx, batch, grad); err != nil {
				return nil, base, err
			}
			if err := optimizer.update(m.weights[:base.Parameters], grad); err != nil {
				return nil, base, err
			}
			for i := range positions {
				positions[i] *= 0.95
			}
		}
		selection, err := m.measureSite(ctx, data.selection, prior)
		if err != nil {
			return nil, base, err
		}
		if selection.loss < bestLoss {
			best = slices.Clone(m.weights)
			bestLoss, report.Epochs = selection.loss, epoch
		} else if epoch-report.Epochs >= 5 {
			break
		}
	}
	m.weights = best
	report.After, err = m.accumulate(ctx, order, grad)
	if err != nil {
		return nil, report, err
	}
	if report.After >= report.Before {
		return nil, report, fmt.Errorf("%w: Trainingsverlust ist nicht gesunken", ErrSiteValidation)
	}
	calibration, err := m.measureSite(ctx, data.calibration, prior)
	if err != nil {
		return nil, report, err
	}
	report.CalibrationKnown, report.CalibrationUnseen = calibration.known, calibration.unseen
	report.CalibrationUnique = len(calibration.unique)
	report.Threshold = siteThreshold(calibration.unique, report.Vocabulary)
	check, err := m.measureSite(ctx, data.validation, prior)
	report.Known, report.Unseen = check.known, check.unseen
	report.ValidationLoss, report.BaselineLoss, report.TransitionLoss = check.loss, check.baseline, check.transition
	if err != nil {
		return nil, report, err
	}
	report.ValidationUnique = len(check.prefixes)
	report.ValidationNovel = m.countNovel(check.prefixes, data.train, data.selection, data.calibration)
	if report.ValidationNovel == 0 {
		return nil, report, fmt.Errorf("%w: alle bewerteten Prüfabläufe waren bereits als Anfang einer früheren Sitzung bekannt", ErrInsufficientSiteData)
	}
	for _, p := range check.scores {
		if p < report.Threshold {
			report.Flagged++
		}
	}
	if err = report.checkQuality(); err != nil {
		return nil, report, err
	}
	m.training.Epochs, m.training.Seed = report.Epochs, seed
	m.training.DataSHA256, m.training.Sequences = hex.EncodeToString(digest.Sum(nil)), len(train)
	return m, report, nil
}

// Estimate the first-order transition distribution with one pseudocount
// shared uniformly by all event classes. Normalization cancels inside
// softmax. The transformer learns a residual for the rest of the history.
func transitionPrior(rows [][]int, vocab int) []float64 {
	bias := make([]float64, vocab*vocab)
	for _, row := range rows {
		for i := 1; i < len(row); i++ {
			bias[row[i-1]*vocab+row[i]]++
		}
	}
	for i, n := range bias {
		bias[i] = math.Log1p(n * float64(vocab))
	}
	return bias
}
