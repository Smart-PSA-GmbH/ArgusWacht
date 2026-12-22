// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package transformer

import (
	"math"
	"slices"
	"sync"
	"testing"
)

// Evaluate each target independently from its prefix, without using the
// batched loss or any backward-pass operations.
func prefixLoss(weights []float64, vocab int, ids, targets []int) float64 {
	var loss float64
	for t, target := range targets {
		loss -= math.Log(forward(weights, vocab, ids[:t+1])[target])
	}
	return loss
}

func TestNetworkGradients(t *testing.T) {
	const vocab = 5
	ids, targets := []int{1, 3, 1, 0}, []int{3, 1, 0, 4}
	w := initialize(vocab, 42)
	grad := make([]float64, len(w))
	loss := backward(w, grad, vocab, ids, targets)
	if want := prefixLoss(w, vocab, ids, targets); !(math.Abs(loss-want) < 1e-12) {
		t.Fatalf("loss = %g, prefix sum = %g", loss, want)
	}

	p, g := unpack(w, vocab), unpack(grad, vocab)
	checked := 0
	check := func(name string, values, derivatives []float64) {
		t.Helper()
		checked += len(values)
		// Check the largest derivative in each quarter of the block. The
		// split also samples different attention heads and embedding rows.
		for part := range 4 {
			start, end := part*len(values)/4, (part+1)*len(values)/4
			i := start
			for j := start; j < end; j++ {
				if math.Abs(derivatives[j]) > math.Abs(derivatives[i]) {
					i = j
				}
			}
			const eps = 1e-5
			original := values[i]
			values[i] = original + eps
			plus := prefixLoss(w, vocab, ids, targets)
			values[i] = original - eps
			minus := prefixLoss(w, vocab, ids, targets)
			values[i] = original
			want := (plus - minus) / (2 * eps)
			if !(math.Abs(derivatives[i]-want) < 1e-6*(1+math.Abs(want))) {
				t.Errorf("%s[%d]: gradient = %g, finite difference = %g", name, i, derivatives[i], want)
			}
		}
	}
	check("token", p.token, g.token)
	check("position", p.position, g.position)
	check("attention gain", p.beforeAttention.gain, g.beforeAttention.gain)
	check("attention bias", p.beforeAttention.bias, g.beforeAttention.bias)
	check("query", p.query, g.query)
	check("key", p.key, g.key)
	check("value", p.value, g.value)
	check("mix", p.mix, g.mix)
	check("feed gain", p.beforeFeedForward.gain, g.beforeFeedForward.gain)
	check("feed bias", p.beforeFeedForward.bias, g.beforeFeedForward.bias)
	check("up", p.up, g.up)
	check("up bias", p.upBias, g.upBias)
	check("down", p.down, g.down)
	check("down bias", p.downBias, g.downBias)
	check("output gain", p.beforeOutput.gain, g.beforeOutput.gain)
	check("output beta", p.beforeOutput.bias, g.beforeOutput.bias)
	check("output", p.output, g.output)
	check("output bias", p.outputBias, g.outputBias)
	if checked != len(grad) {
		t.Fatalf("checked %d out of %d parameters by block", checked, len(grad))
	}

	first := slices.Clone(grad)
	backward(w, grad, vocab, ids, targets)
	for i, v := range first {
		if !(math.Abs(grad[i]-2*v) < 1e-12) {
			t.Fatalf("gradient %d did not accumulate", i)
		}
	}
}

func TestNetworkCausalityAndHistory(t *testing.T) {
	const vocab = 7
	w := initialize(vocab, 91)
	p := unpack(w, vocab)
	ids := make([]int, Window)
	for i := range ids {
		ids[i] = i % vocab
	}
	var states [Window]tokenState
	encode(&p, ids, 0, &states)
	for i := range ids {
		probs := make([]float64, vocab)
		states[i].logits(&p, probs)
		softmax(probs)
		if !slices.Equal(probs, forward(w, vocab, ids[:i+1])) {
			t.Fatalf("prediction at %d depends on a later token", i)
		}
		var sum float64
		for _, prob := range probs {
			if !(prob >= 0 && prob <= 1) {
				t.Fatalf("invalid probability %g", prob)
			}
			sum += prob
		}
		if math.Abs(sum-1) > 1e-12 {
			t.Fatalf("probabilities sum to %g", sum)
		}
	}
	previous := forward(w, vocab, ids)
	ids[0], ids[1] = ids[1], ids[0]
	if slices.Equal(previous, forward(w, vocab, ids)) {
		t.Fatal("changing the order of earlier tokens had no effect")
	}
}

func TestNetworkLearnsNextTokens(t *testing.T) {
	const vocab = 6
	ids, targets := []int{1, 3, 4, 3, 2}, []int{3, 4, 3, 2, 0}
	w := initialize(vocab, 7)
	grad := make([]float64, len(w))
	initial := prefixLoss(w, vocab, ids, targets)
	for range 30 {
		clear(grad)
		backward(w, grad, vocab, ids, targets)
		for i, g := range grad {
			w[i] -= 0.02 * g / float64(len(ids))
		}
	}
	final := prefixLoss(w, vocab, ids, targets)
	if !(final < initial/3) {
		t.Fatalf("training loss: %g -> %g", initial, final)
	}
}

func TestNetworkExtremeLogits(t *testing.T) {
	const vocab = 3
	w := make([]float64, parameterCount(vocab))
	p := unpack(w, vocab)
	p.outputBias[0], p.outputBias[1] = 1000, -1000
	grad := make([]float64, len(w))
	loss := backward(w, grad, vocab, []int{0}, []int{1})
	if loss != 2000 {
		t.Fatalf("loss = %g, want 2000", loss)
	}
	for i, v := range grad {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			t.Fatalf("nonfinite gradient at %d", i)
		}
	}
}

func TestNetworkConcurrentPrediction(t *testing.T) {
	const vocab = 8
	w := initialize(vocab, 2)
	original := initialize(vocab, 2)
	ids := []int{0, 3, 2}
	want := forward(w, vocab, ids)
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got := forward(w, vocab, ids)
			if !slices.Equal(got, want) {
				t.Error("concurrent prediction changed")
			}
			clear(got)
		}()
	}
	wg.Wait()
	if !slices.Equal(w, original) || !slices.Equal(ids, []int{0, 3, 2}) {
		t.Fatal("non-reproducible initialization or mutation during prediction")
	}
}
