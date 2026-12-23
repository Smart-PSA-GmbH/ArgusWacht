// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

// Package transformer learns to predict the next monitoring event in a session.
package transformer

import "regexp"

const maxVocabulary = 1024

var eventToken = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,62}\.[a-z][a-z0-9_-]{0,62}\.(ok|failed)$`)

// ValidToken reports whether token is a service.action.outcome label.
func ValidToken(token string) bool { return eventToken.MatchString(token) }

// A trained or loaded Model is immutable and safe for concurrent inference.
type Model struct {
	tokens      []string
	ids         map[string]int
	weights     []float64
	transitions []float64
	training    trainingInfo
	device      Accelerator
	threshold   float64
}

func (*Model) Name() string     { return "Smart PSA Event Transformer" }
func (*Model) ContextSize() int { return Window }

// Alternative gives the conditional probability of an event label, not
// the probability that a user or an action is malicious.
type Alternative struct {
	Token       string  `json:"token"`
	Probability float64 `json:"probability"`
}

// KnownHistory returns the contiguous context consumed by this model.
// The result aliases the input and excludes everything up to the last unknown.
func (m *Model) KnownHistory(history []string) []string {
	start := len(history)
	for start > 0 && len(history)-start < Window {
		if _, ok := m.ids[history[start-1]]; !ok {
			break
		}
		start--
	}
	return history[start:]
}

// Score uses only the contiguous known suffix after the last unknown event.
func (m *Model) Score(history []string, next string) (float64, bool) {
	p, known, _ := m.predict(history, next, false)
	return p, known
}

// Predict returns the three most likely continuations from the same
// forward pass as the actual score. Equal scores retain vocabulary order.
func (m *Model) Predict(history []string, next string) (float64, bool, []Alternative) {
	return m.predict(history, next, true)
}

func (m *Model) predict(history []string, next string, explain bool) (float64, bool, []Alternative) {
	if m == nil {
		return 0, false, nil
	}
	target, known := m.ids[next]
	if !known {
		return 0, false, nil
	}
	var ids [Window]int
	history = m.KnownHistory(history)
	if len(history) == 0 {
		return 0, false, nil
	}
	for i, token := range history {
		ids[i] = m.ids[token]
	}
	prob := m.infer(ids[:len(history)], target)
	if !explain {
		return prob[target], true, nil
	}
	var best [3]Alternative
	n := 0
	for i, p := range prob {
		pos := n
		for pos > 0 && best[pos-1].Probability < p {
			pos--
		}
		if pos < len(best) {
			copy(best[pos+1:], best[pos:])
			best[pos] = Alternative{Token: m.tokens[i], Probability: p}
			n = min(n+1, len(best))
		}
	}
	return prob[target], true, best[:n]
}
