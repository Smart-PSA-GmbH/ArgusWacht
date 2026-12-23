// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package transformer

import (
	"math"
	"slices"
)

// Accelerator only receives the numeric parameters and token indices.
// Return nil to use the standard CPU path for this event.
type Accelerator interface {
	Logits(weights []float64, vocab int, ids []int, reference func() []float64) []float64
}

// WithDevice shares the immutable model weights. Training and validation
// always use the CPU so the saved model is independent of the host device.
func (m *Model) WithDevice(a Accelerator, threshold float64) *Model {
	if m == nil || a == nil {
		return m
	}
	c := *m
	c.device, c.threshold = a, threshold
	return &c
}

func (m *Model) infer(ids []int, target int) []float64 {
	v := len(m.tokens)
	if m.device != nil {
		out := m.device.Logits(m.weights, v, ids, func() []float64 { return logits(m.weights, v, ids) })
		if len(out) == v {
			addPrior(out, m.transitions, ids[len(ids)-1])
			softmax(out)
			// Single precision on the device must not flip borderline
			// decisions. Recheck that narrow band in the original precision.
			if math.Abs(out[target]-m.threshold) > 1e-4 {
				return out
			}
		}
	}
	out := logits(m.weights, v, ids)
	addPrior(out, m.transitions, ids[len(ids)-1])
	softmax(out)
	return out
}

// CheckDevice exercises real attention, masking and output projection
// with synthetic parameters. Empty output must not pass via CPU fallback.
func CheckDevice(a Accelerator) bool {
	const vocab = 37
	weights := withDistance(initialize(vocab, 27))
	for _, n := range []int{1, 5, Window} {
		ids := make([]int, n)
		for i := range ids {
			ids[i] = (7*i + 2) % vocab
		}
		ref := logits(weights, vocab, ids)
		got := a.Logits(weights, vocab, ids, func() []float64 { return slices.Clone(ref) })
		if !Matches(ref, got) {
			return false
		}
	}
	return true
}

func Matches(want, got []float64) bool {
	if len(got) != len(want) || len(want) == 0 {
		return false
	}
	for i, v := range want {
		if !(math.Abs(v-got[i]) <= 5e-5*(1+math.Abs(v))) {
			return false
		}
	}
	return true
}
