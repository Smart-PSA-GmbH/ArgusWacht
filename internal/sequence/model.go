// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

// Package sequence learns conditional event frequencies from independent
// sequences of non-personal action labels. No raw session history is retained.
package sequence

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
)

const minObservations = 5

var validToken = regexp.MustCompile(`^[a-z0-9._-]{1,160}$`)

// The empty first label denotes a one-event context.
type suffix [2]string

type counts struct {
	total uint64
	next  map[string]uint64
}

// Model is read-only after training and can be shared by concurrent callers.
type Model struct {
	vocabulary  map[string]bool
	transitions map[suffix]*counts
}

// Train expects one independent sequence per line. Labels are event types,
// never account names, addresses or session IDs. Empty lines are skipped.
func Train(r io.Reader) (*Model, error) {
	if r == nil {
		return nil, errors.New("Trainingsdaten fehlen")
	}
	m := &Model{vocabulary: make(map[string]bool), transitions: make(map[suffix]*counts)}
	observe := func(key suffix, next string) {
		c := m.transitions[key]
		if c == nil {
			c = &counts{next: make(map[string]uint64)}
			m.transitions[key] = c
		}
		c.total++
		c.next[next]++
	}

	scanner := bufio.NewScanner(r)
	for line := 1; scanner.Scan(); line++ {
		tokens := strings.FieldsFunc(scanner.Text(), func(r rune) bool { return r == ' ' })
		if len(tokens) == 0 {
			continue
		}
		if len(tokens) < 2 {
			return nil, fmt.Errorf("Zeile %d benötigt mindestens zwei Ereignisse", line)
		}
		var previous suffix
		for _, token := range tokens {
			if !validToken.MatchString(token) {
				return nil, fmt.Errorf("ungültiges Ereignis in Zeile %d", line)
			}
			token = strings.Clone(token)
			m.vocabulary[token] = true
			if previous[1] != "" {
				observe(suffix{"", previous[1]}, token)
			}
			if previous[0] != "" {
				observe(previous, token)
			}
			previous = suffix{previous[1], token}
		}
	}
	if scanner.Err() != nil {
		return nil, errors.New("Fehler beim Lesen der Trainingsdaten oder zu lange Zeile")
	}
	if len(m.transitions) == 0 {
		return nil, errors.New("keine Trainingssequenzen vorhanden")
	}
	return m, nil
}

// Score uses the longest sufficiently observed suffix of up to two labels.
// A single pseudo-observation is distributed uniformly over the vocabulary.
// Unknown labels in that window or insufficient evidence yield (0, false).
func (m *Model) Score(history []string, next string) (float64, bool) {
	if m == nil || len(history) == 0 || !m.vocabulary[next] {
		return 0, false
	}
	window := history[max(0, len(history)-2):]
	var key suffix
	for _, label := range window {
		if !m.vocabulary[label] {
			return 0, false
		}
		key = suffix{key[1], label}
	}
	c := m.transitions[key]
	if c == nil || c.total < minObservations {
		c = m.transitions[suffix{"", key[1]}]
	}
	if c == nil || c.total < minObservations {
		return 0, false
	}
	prior := 1 / float64(len(m.vocabulary))
	return (float64(c.next[next]) + prior) / (float64(c.total) + 1), true
}

func (*Model) ContextSize() int { return 2 }
func (*Model) Name() string     { return "Häufigkeitsmodell" }
