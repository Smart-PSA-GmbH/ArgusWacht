// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package transformer

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"math/rand"
	"slices"
	"strings"
)

const (
	MaxDataBytes = 32 << 20
	MaxSequences = 100_000
	maxEpochs    = 1000
	batchSize    = 8
)

// Before and After are mean cross-entropies in nats on the entire training
// corpus. Each sequence of n events contributes n-1 predictions.
type Stats struct {
	Before, After                             float64
	Sequences, Tokens, Vocabulary, Parameters int
}

func readSequences(ctx context.Context, data io.Reader, m *Model) ([][]int, error) {
	input := &io.LimitedReader{R: data, N: MaxDataBytes + 1}
	scanner := bufio.NewScanner(input)
	scanner.Buffer(make([]byte, 4096), 4096)
	var sequences [][]int
	for line := 1; scanner.Scan(); line++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		tokens := strings.FieldsFunc(scanner.Text(), func(r rune) bool { return r == ' ' })
		if len(tokens) == 0 {
			continue
		}
		if len(tokens) < 2 || len(tokens) > Window+1 {
			return nil, fmt.Errorf("Zeile %d benötigt 2 bis %d Ereignisse", line, Window+1)
		}
		if len(sequences) >= MaxSequences {
			return nil, fmt.Errorf("höchstens %d Trainingssequenzen erlaubt", MaxSequences)
		}
		ids := make([]int, len(tokens))
		for i, token := range tokens {
			id, known := m.ids[token]
			if !known {
				if !ValidToken(token) {
					return nil, fmt.Errorf("ungültiges Ereignis in Zeile %d", line)
				}
				if len(m.tokens) >= maxVocabulary {
					return nil, fmt.Errorf("höchstens %d verschiedene Ereignisse erlaubt", maxVocabulary)
				}
				id = len(m.tokens)
				token = strings.Clone(token)
				m.ids[token] = id
				m.tokens = append(m.tokens, token)
			}
			ids[i] = id
		}
		sequences = append(sequences, ids)
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("Trainingsdaten konnten nicht gelesen werden: %w", err)
	}
	if input.N == 0 {
		return nil, errors.New("Trainingsdaten überschreiten 32 MiB")
	}
	if len(m.tokens) < 2 {
		return nil, errors.New("mindestens zwei verschiedene Ereignisse erforderlich")
	}
	return sequences, nil
}

// accumulate evaluates one fixed set of weights with teacher forcing.
func (m *Model) accumulate(ctx context.Context, sequences [][]int, grad []float64) (float64, error) {
	clear(grad)
	var sum float64
	var count int
	for _, row := range sequences {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		n := len(row) - 1
		sum += backwardWithPrior(m.weights, grad, len(m.tokens), row[:n], row[1:], m.transitions)
		count += n
	}
	if math.IsNaN(sum) || math.IsInf(sum, 0) {
		return 0, errors.New("numerischer Fehler beim Training")
	}
	for i := range grad {
		grad[i] /= float64(count)
	}
	return sum / float64(count), nil
}

type adam struct {
	first, second []float64
	step          int
}

func (a *adam) update(weights, grad []float64) error {
	const beta1, beta2, rate, epsilon = 0.9, 0.999, 0.003, 1e-8
	var squaredNorm float64
	for _, g := range grad {
		squaredNorm += g * g
	}
	if math.IsNaN(squaredNorm) || math.IsInf(squaredNorm, 0) {
		return errors.New("ungültiger Gradient")
	}
	// Clip the global L2 norm of the mean gradient before updating moments.
	scale := 1 / max(1, math.Sqrt(squaredNorm))
	a.step++
	bias1 := 1 - math.Pow(beta1, float64(a.step))
	bias2 := 1 - math.Pow(beta2, float64(a.step))
	for i, g := range grad {
		g *= scale
		a.first[i] = beta1*a.first[i] + (1-beta1)*g
		a.second[i] = beta2*a.second[i] + (1-beta2)*g*g
		weights[i] -= rate * (a.first[i] / bias1) / (math.Sqrt(a.second[i]/bias2) + epsilon)
	}
	return nil
}

// Train starts from random weights and shuffles complete sessions each epoch.
// The same input order, epoch count and seed reproduce the training run.
func Train(ctx context.Context, data io.Reader, epochs int, seed int64) (*Model, Stats, error) {
	if data == nil {
		return nil, Stats{}, errors.New("Trainingsdaten fehlen")
	}
	if epochs < 1 || epochs > maxEpochs {
		return nil, Stats{}, fmt.Errorf("Anzahl der Epochen muss zwischen 1 und %d liegen", maxEpochs)
	}
	if err := ctx.Err(); err != nil {
		return nil, Stats{}, err
	}
	m := &Model{ids: make(map[string]int)}
	digest := sha256.New()
	sequences, err := readSequences(ctx, io.TeeReader(data, digest), m)
	if err != nil {
		return nil, Stats{}, err
	}
	m.weights = initialize(len(m.tokens), seed)
	stats := Stats{Sequences: len(sequences), Vocabulary: len(m.tokens), Parameters: len(m.weights)}
	for _, row := range sequences {
		stats.Tokens += len(row)
	}
	grad := make([]float64, stats.Parameters)
	stats.Before, err = m.accumulate(ctx, sequences, grad)
	if err != nil {
		return nil, Stats{}, err
	}
	optimizer := adam{first: make([]float64, stats.Parameters), second: make([]float64, stats.Parameters)}
	rng := rand.New(rand.NewSource(seed))
	order := slices.Clone(sequences)
	for range epochs {
		rng.Shuffle(len(order), func(i, j int) { order[i], order[j] = order[j], order[i] })
		for batch := range slices.Chunk(order, batchSize) {
			if _, err := m.accumulate(ctx, batch, grad); err != nil {
				return nil, Stats{}, err
			}
			if err := optimizer.update(m.weights, grad); err != nil {
				return nil, Stats{}, err
			}
		}
	}
	stats.After, err = m.accumulate(ctx, sequences, grad)
	if err != nil {
		return nil, Stats{}, err
	}
	m.training = trainingInfo{Epochs: epochs, Seed: seed, DataSHA256: hex.EncodeToString(digest.Sum(nil)), Sequences: stats.Sequences, Tokens: stats.Tokens}
	return m, stats, nil
}
