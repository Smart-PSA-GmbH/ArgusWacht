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
}

// Group by first appearance in the recent window. A workflow recurring on
// both sides of the cut must never serve as its own validation example.
func siteSplit(ctx context.Context, sessions [][]string) (train, validation [][]string, err error) {
	type group struct {
		row    []string
		copies int
	}
	var groups []group
	byPattern := make(map[string]int)
	for _, row := range sessions[max(0, len(sessions)-siteSessions):] {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		if len(row) < 2 || len(row) > Window+1 {
			return nil, nil, fmt.Errorf("%w: ungültige Sitzungslänge", ErrInsufficientSiteData)
		}
		for _, token := range row {
			if !ValidToken(token) || !strings.HasSuffix(token, ".ok") {
				return nil, nil, fmt.Errorf("%w: nur erfolgreiche Ereignistypen zulässig", ErrInsufficientSiteData)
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
	cut := len(groups) * 4 / 5
	for i, g := range groups {
		for range g.copies {
			if i < cut {
				train = append(train, g.row)
			} else {
				validation = append(validation, g.row)
			}
		}
	}
	if len(groups) < 4 || len(train)+len(validation) < 32 || len(train) < 16 {
		return train, validation, ErrInsufficientSiteData
	}
	return train, validation, nil
}

// Evaluate every prefix exactly as live inference does, including abstentions
// and the reset of context after unknown events. No validation-only token can
// enter the vocabulary.
func (m *Model) validateSite(ctx context.Context, rows [][]string, r *SiteReport) error {
	var scores []float64
	for len(rows) > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		// Adjacent copies contribute their full frequency at the cost of
		// one inference per prefix.
		row := rows[0]
		n := 1
		for n < len(rows) && slices.Equal(row, rows[n]) {
			n++
		}
		rows = rows[n:]
		for i := 1; i < len(row); i++ {
			p, ok := m.Score(row[:i], row[i])
			if !ok {
				r.Unseen += n
				continue
			}
			if !(p > 0 && p <= 1) {
				return ErrSiteValidation
			}
			for range n {
				scores = append(scores, p)
			}
			r.ValidationLoss -= float64(n) * math.Log(p)
		}
	}
	r.Known = len(scores)
	if r.Known > 0 {
		r.ValidationLoss /= float64(r.Known)
	}
	if r.Unseen*4 > r.Known {
		return fmt.Errorf("%w: weniger als 80 %% der Übergänge auswertbar", ErrSiteValidation)
	}
	if r.Known < 8 {
		return fmt.Errorf("%w: weniger als acht auswertbare Übergänge zur Validierung", ErrInsufficientSiteData)
	}

	// With the strict p < threshold decision, at most 2% of these known
	// normal transitions are flagged. Below 50 scores use the minimum.
	// This is an empirical calibration, not a future false positive bound.
	slices.Sort(scores)
	r.Threshold = min(0.10, scores[len(scores)/50])
	r.Flagged, _ = slices.BinarySearch(scores, r.Threshold)
	return nil
}

// TrainSite fits the site's own weights from successful normal sessions,
// supplied oldest first. The most recently introduced fifth of the distinct
// patterns is used to select the epoch count and to calibrate the threshold.
// The caller must keep independent tests separate from these inputs.
func TrainSite(ctx context.Context, sessions [][]string) (*Model, SiteReport, error) {
	if err := ctx.Err(); err != nil {
		return nil, SiteReport{}, err
	}
	train, validation, err := siteSplit(ctx, sessions)
	base := SiteReport{Sessions: len(train) + len(validation), Training: len(train), Validation: len(validation)}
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

	m.weights = initialize(len(m.tokens), seed)
	base.Vocabulary, base.Parameters = len(m.tokens), len(m.weights)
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
	var report SiteReport
	for epoch := 1; epoch <= last; epoch++ {
		rng.Shuffle(len(order), func(i, j int) { order[i], order[j] = order[j], order[i] })
		for batch := range slices.Chunk(order, batchSize) {
			if _, err := m.accumulate(ctx, batch, grad); err != nil {
				return nil, base, err
			}
			if err := optimizer.update(m.weights, grad); err != nil {
				return nil, base, err
			}
			for i := range positions {
				positions[i] *= 0.95
			}
		}
		r := base
		r.Epochs = epoch
		if err := m.validateSite(ctx, validation, &r); err != nil {
			return nil, r, err
		}
		if best == nil || r.ValidationLoss < report.ValidationLoss {
			best, report = slices.Clone(m.weights), r
		} else if epoch-report.Epochs >= 5 {
			break
		}
	}
	m.weights = best
	report.After, err = m.accumulate(ctx, order, grad)
	if err != nil {
		return nil, report, err
	}
	if report.After >= report.Before || report.ValidationLoss >= math.Log(float64(report.Vocabulary)) {
		return nil, report, fmt.Errorf("%w: keine ausreichende Verbesserung gegenüber Zufall", ErrSiteValidation)
	}
	m.training.Epochs, m.training.Seed = report.Epochs, seed
	m.training.DataSHA256, m.training.Sequences = hex.EncodeToString(digest.Sum(nil)), len(train)
	return m, report, nil
}
