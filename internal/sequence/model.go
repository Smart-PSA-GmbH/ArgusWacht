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

const (
	contextSize     = 3
	minObservations = 5
	maxDataBytes    = 32 << 20
	maxSequences    = 100_000
	maxEvents       = 17
	maxVocabulary   = 1024
	maxTransitions  = 1 << 18
)

var validToken = regexp.MustCompile(`^[a-z0-9._-]{1,160}$`)

// Newest label first. Vocabulary IDs start at one, leaving zero for padding.
type suffix [contextSize]uint16

type transition struct {
	history suffix
	next    uint16
}

// Model is read-only after training and can be shared by concurrent callers.
type Model struct {
	vocabulary  map[string]uint16
	totals      map[suffix]uint32
	transitions map[transition]uint32
}

// Train expects one independent sequence per line. Labels are event types,
// never account names, addresses or session IDs. Empty lines are skipped.
func Train(r io.Reader) (*Model, error) {
	if r == nil {
		return nil, errors.New("Trainingsdaten fehlen")
	}
	m := &Model{
		vocabulary:  make(map[string]uint16),
		totals:      make(map[suffix]uint32),
		transitions: make(map[transition]uint32),
	}
	input := &io.LimitedReader{R: r, N: maxDataBytes + 1}
	scanner := bufio.NewScanner(input)
	scanner.Buffer(make([]byte, 4096), 4096)
	sequences := 0
	for line := 1; scanner.Scan(); line++ {
		tokens := strings.FieldsFunc(scanner.Text(), func(r rune) bool { return r == ' ' })
		if len(tokens) == 0 {
			continue
		}
		if len(tokens) < 2 || len(tokens) > maxEvents {
			return nil, fmt.Errorf("Zeile %d benötigt 2 bis %d Ereignisse", line, maxEvents)
		}
		sequences++
		if sequences > maxSequences {
			return nil, fmt.Errorf("höchstens %d Trainingssequenzen erlaubt", maxSequences)
		}
		var ids [maxEvents]uint16
		for i, token := range tokens {
			id := m.vocabulary[token]
			if id == 0 {
				if !validToken.MatchString(token) {
					return nil, fmt.Errorf("ungültiges Ereignis in Zeile %d", line)
				}
				if len(m.vocabulary) >= maxVocabulary {
					return nil, fmt.Errorf("höchstens %d verschiedene Ereignisse erlaubt", maxVocabulary)
				}
				id = uint16(len(m.vocabulary) + 1)
				m.vocabulary[strings.Clone(token)] = id
			}
			ids[i] = id
			var history suffix
			for depth := 0; depth < min(i, contextSize); depth++ {
				history[depth] = ids[i-1-depth]
				key := transition{history, id}
				if len(m.transitions) >= maxTransitions && m.transitions[key] == 0 {
					return nil, fmt.Errorf("höchstens %d verschiedene Übergänge erlaubt", maxTransitions)
				}
				m.totals[history]++
				m.transitions[key]++
			}
		}
	}
	if scanner.Err() != nil {
		return nil, errors.New("Fehler beim Lesen der Trainingsdaten oder zu lange Zeile")
	}
	if input.N == 0 {
		return nil, errors.New("Trainingsdaten überschreiten 32 MiB")
	}
	if len(m.transitions) == 0 {
		return nil, errors.New("keine Trainingssequenzen vorhanden")
	}
	return m, nil
}

// Score uses the longest sufficiently observed suffix of up to three labels.
// A single pseudo-observation is distributed uniformly over the vocabulary.
// Unknown labels in that window or insufficient evidence yield (0, false).
func (m *Model) Score(history []string, next string) (float64, bool) {
	if m == nil || len(history) == 0 || m.vocabulary[next] == 0 {
		return 0, false
	}
	n := min(len(history), contextSize)
	var key suffix
	for i := range n {
		key[i] = m.vocabulary[history[len(history)-1-i]]
		if key[i] == 0 {
			return 0, false
		}
	}
	for ; n > 0; n-- {
		if total := m.totals[key]; total >= minObservations {
			count := m.transitions[transition{key, m.vocabulary[next]}]
			prior := 1 / float64(len(m.vocabulary))
			return (float64(count) + prior) / (float64(total) + 1), true
		}
		key[n-1] = 0
	}
	return 0, false
}

func (*Model) ContextSize() int { return contextSize }
func (*Model) Name() string     { return "Häufigkeitsmodell" }
