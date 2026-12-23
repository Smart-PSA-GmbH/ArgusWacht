// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package transformer

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strings"
)

// Unconditional next-event frequencies with one pseudocount per type.
// No selection, calibration or validation event enters these counts.
func sitePrior(training [][]string) map[string]float64 {
	counts := make(map[string]float64)
	n := 0
	for _, row := range training {
		for i, t := range row {
			if counts[t] == 0 {
				counts[t] = 1
				n++
			}
			if i > 0 {
				counts[t]++
				n++
			}
		}
	}
	for k, v := range counts {
		counts[k] = v / float64(n)
	}
	return counts
}

type siteMetrics struct {
	known, unseen              int
	loss, baseline, transition float64
	scores, unique             []float64
	prefixes                   map[string]bool
}

// Scores use exactly the same known suffix as live inference. Repeated
// sessions affect measured frequencies, but never multiply calibration support.
func (m *Model) measureSite(ctx context.Context, rows [][]string, prior map[string]float64) (siteMetrics, error) {
	var r siteMetrics
	r.prefixes = map[string]bool{}
	// The stand-alone first-order comparator uses the very same counts
	// and scored transitions as the residual network.
	logTotals := make([]float64, len(m.tokens))
	if m.transitions != nil {
		for i := range logTotals {
			row := m.transitions[i*len(m.tokens) : (i+1)*len(m.tokens)]
			var total float64
			for _, bias := range row {
				total += math.Exp(bias)
			}
			logTotals[i] = math.Log(total)
		}
	}
	workflows := 0
	for len(rows) > 0 {
		if err := ctx.Err(); err != nil {
			return r, err
		}
		row := rows[0]
		n := 1
		for n < len(rows) && slices.Equal(row, rows[n]) {
			n++
		}
		rows = rows[n:]
		before := len(r.scores)
		start := 0
		for i := 1; i < len(row); i++ {
			if _, known := m.ids[row[i-1]]; !known {
				start = i
			}
			p, ok := m.Score(row[start:i], row[i])
			if !ok {
				r.unseen += n
				continue
			}
			if !(p > 0 && p <= 1 && prior[row[i]] > 0) {
				return r, ErrSiteValidation
			}
			key := strings.Join(row[start:i+1], " ")
			if !r.prefixes[key] {
				r.unique = append(r.unique, p)
				r.prefixes[key] = true
			}
			for range n {
				r.scores = append(r.scores, p)
			}
			r.loss -= float64(n) * math.Log(p)
			r.baseline -= float64(n) * math.Log(prior[row[i]])
			if m.transitions != nil {
				from, to := m.ids[row[i-1]], m.ids[row[i]]
				r.transition += float64(n) * (logTotals[from] - m.transitions[from*len(m.tokens)+to])
			}
		}
		if len(r.scores) > before {
			workflows++
		}
	}
	r.known = len(r.scores)
	if r.unseen*4 > r.known {
		return r, fmt.Errorf("%w: weniger als 80 %% der Übergänge auswertbar", ErrSiteValidation)
	}
	if r.known < 8 || workflows < 2 || len(r.unique) < 4 {
		return r, fmt.Errorf("%w: zu wenige verschiedene auswertbare Übergänge", ErrInsufficientSiteData)
	}
	r.loss /= float64(r.known)
	r.baseline /= float64(r.known)
	r.transition /= float64(r.known)
	return r, nil
}

// A shorter workflow can be an exact prefix of a longer training session.
// Remove previously scored context-target pairs from the final set, also
// accounting for the context reset after unknown events. Consume the map.
func (m *Model) countNovel(remaining map[string]bool, earlier ...[][]string) int {
	for _, rows := range earlier {
		for j, row := range rows {
			if j > 0 && slices.Equal(rows[j-1], row) {
				continue
			}
			start := 0
			for i, t := range row {
				if _, known := m.ids[t]; !known {
					start = i + 1
				} else if i > start {
					delete(remaining, strings.Join(row[start:i+1], " "))
				}
			}
		}
	}
	return len(remaining)
}

// A single extremely unlikely normal action must not silence the detector.
// Limit the empirical lower tail to between 1/4 and 1 times the uniform
// probability, subject to the 10% cap. A noisy model must pass a separate
// normal-traffic check with that threshold, never recalibrate on its results.
func siteThreshold(unique []float64, vocab int) float64 {
	slices.Sort(unique)
	uniform := 1 / float64(vocab)
	return min(.10, uniform, max(uniform/4, unique[len(unique)/50]))
}

func (r SiteReport) checkQuality() error {
	if !(r.ValidationLoss < min(math.Log(float64(r.Vocabulary)), r.BaselineLoss)) {
		return fmt.Errorf("%w: keine Verbesserung gegenüber Gleichverteilung und Ereignishäufigkeit", ErrSiteValidation)
	}
	if r.Flagged*10 > r.Known {
		return fmt.Errorf("%w: mehr als 10 %% der normalen Prüfereignisse markiert", ErrSiteValidation)
	}
	return nil
}

// ValidSiteReport also accepts the original two-way split for v1 weights.
// New snapshots must contain all four counts and match the trained model.
func (m *Model) ValidSiteReport(r *SiteReport) bool {
	if m == nil || r == nil || r.Sessions < 32 || r.Sessions > siteSessions || r.Training < 16 || r.Training > r.Sessions ||
		r.Validation < 1 || r.Validation > r.Sessions || r.Known < 8 || r.Known > r.Validation*Window ||
		r.Threshold <= 0 || r.Threshold > .1 || r.Flagged < 0 || r.Flagged > r.Known {
		return false
	}
	if m.transitions == nil {
		return r.Calibration == 0 && r.Selection == 0 && r.Training+r.Validation == r.Sessions
	}
	vocab := len(m.tokens)
	if r.Patterns < sitePatterns || r.Patterns > r.Sessions || r.Selection < 2 || r.Selection > r.Sessions ||
		r.Calibration < 2 || r.Calibration > r.Sessions || r.Validation < 2 ||
		r.Sessions != r.Training+r.Selection+r.Calibration+r.Validation ||
		r.CalibrationKnown < 8 || r.CalibrationKnown > r.Calibration*Window ||
		r.CalibrationUnique < 4 || r.CalibrationUnique > r.CalibrationKnown ||
		r.CalibrationUnseen < 0 || r.CalibrationUnseen > r.CalibrationKnown/4 ||
		r.CalibrationKnown+r.CalibrationUnseen > r.Calibration*Window || r.CalibrationKnown+r.CalibrationUnseen < r.Calibration ||
		r.ValidationUnique < 4 || r.ValidationUnique > r.Known || r.ValidationNovel < 1 || r.ValidationNovel > r.ValidationUnique ||
		r.Unseen < 0 || r.Unseen > r.Known/4 || r.Known+r.Unseen > r.Validation*Window || r.Known+r.Unseen < r.Validation {
		return false
	}
	return r.Vocabulary == vocab && r.Parameters == parameterCount(vocab) &&
		r.Training == m.training.Sequences && r.Epochs == m.training.Epochs &&
		r.Threshold >= min(.1, .25/float64(vocab)) && r.Threshold <= min(.1, 1/float64(vocab)) &&
		r.After >= 0 && r.After < r.Before && r.TransitionLoss >= 0 && r.ValidationLoss >= 0 && r.checkQuality() == nil
}
