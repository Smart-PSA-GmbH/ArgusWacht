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
	tokens   []string
	ids      map[string]int
	weights  []float64
	training trainingInfo
}

func (*Model) Name() string     { return "Smart PSA Event Transformer" }
func (*Model) ContextSize() int { return Window }

// Score uses only the contiguous known suffix after the last unknown event.
func (m *Model) Score(history []string, next string) (float64, bool) {
	if m == nil {
		return 0, false
	}
	target, known := m.ids[next]
	if !known {
		return 0, false
	}
	var ids [Window]int
	start := Window
	for i := len(history) - 1; i >= 0 && start > 0; i-- {
		id, ok := m.ids[history[i]]
		if !ok {
			break
		}
		start--
		ids[start] = id
	}
	if start == Window {
		return 0, false
	}
	return forward(m.weights, len(m.tokens), ids[start:])[target], true
}
