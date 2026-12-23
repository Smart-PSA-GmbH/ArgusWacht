// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package transformer

import (
	"math"
	"math/rand"
)

const (
	Window = 16
	Width  = 24
	Heads  = 4
	Hidden = 48

	headWidth = Width / Heads
)

type normWeights struct {
	gain, bias []float64
}

// All matrices are row-major, with one row per input feature. Weights and
// accumulated gradients share this layout, including the serialization order.
type parameters struct {
	token, position            []float64
	beforeAttention            normWeights
	query, key, value, mix     []float64
	beforeFeedForward          normWeights
	up, upBias, down, downBias []float64
	beforeOutput               normWeights
	output, outputBias         []float64
	distance                   [Heads]float64
}

func parameterCount(vocab int) int {
	embeddings := (vocab + Window) * Width
	attention := 4 * Width * Width
	feedForward := 2*Width*Hidden + Hidden + Width
	normalization := 3 * 2 * Width
	output := (Width + 1) * vocab
	return embeddings + attention + feedForward + normalization + output
}

func unpack(data []float64, vocab int) parameters {
	take := func(size int) []float64 {
		part := data[:size:size]
		data = data[size:]
		return part
	}
	norm := func() normWeights { return normWeights{take(Width), take(Width)} }
	p := parameters{
		token:             take(vocab * Width),
		position:          take(Window * Width),
		beforeAttention:   norm(),
		query:             take(Width * Width),
		key:               take(Width * Width),
		value:             take(Width * Width),
		mix:               take(Width * Width),
		beforeFeedForward: norm(),
		up:                take(Width * Hidden),
		upBias:            take(Hidden),
		down:              take(Hidden * Width),
		downBias:          take(Width),
		beforeOutput:      norm(),
		output:            take(Width * vocab),
		outputBias:        take(vocab),
	}
	copy(p.distance[:], data)
	return p
}

// Keep one head global and three at different time scales. These fixed
// slopes follow the trainable tensors in the packed CPU and GPU buffers.
func withDistance(weights []float64) []float64 {
	return append(weights, 0, .125, .5, 1)
}

func initialize(vocab int, seed int64) []float64 {
	data := make([]float64, parameterCount(vocab))
	p := unpack(data, vocab)
	rng := rand.New(rand.NewSource(seed))
	fill := func(matrix []float64, std float64) {
		for i := range matrix {
			matrix[i] = rng.NormFloat64() * std
		}
	}
	for _, matrix := range [][]float64{p.token, p.position, p.query, p.key, p.value, p.mix, p.up, p.output} {
		fill(matrix, 1/math.Sqrt(Width))
	}
	fill(p.down, 1/math.Sqrt(Hidden))
	for i := range Width {
		p.beforeAttention.gain[i] = 1
		p.beforeFeedForward.gain[i] = 1
		p.beforeOutput.gain[i] = 1
	}
	return data
}

type vector [Width]float64

// normalized retains the values needed to differentiate layer normalization.
type normalized struct {
	z, result vector
	invStd    float64
}

func (n *normalized) apply(x *vector, w normWeights) {
	var mean, variance float64
	for _, v := range x {
		mean += v
	}
	mean /= Width
	for i, v := range x {
		n.z[i] = v - mean
		variance += n.z[i] * n.z[i]
	}
	n.invStd = 1 / math.Sqrt(variance/Width+1e-5)
	for i := range Width {
		n.z[i] *= n.invStd
		n.result[i] = w.gain[i]*n.z[i] + w.bias[i]
	}
}

func (n *normalized) backward(w, g normWeights, dy, dx *vector) {
	var sum, projection float64
	for i, v := range dy {
		g.gain[i] += v * n.z[i]
		g.bias[i] += v
		sum += v * w.gain[i]
		projection += v * w.gain[i] * n.z[i]
	}
	for i, v := range dy {
		dx[i] += n.invStd * (v*w.gain[i] - (sum+n.z[i]*projection)/Width)
	}
}

// project adds xW to y, which may already contain a bias or residual.
func project(x, w, y []float64) {
	for i, v := range x {
		row := w[i*len(y) : (i+1)*len(y)]
		for j := range y {
			y[j] += v * row[j]
		}
	}
}

func projectBackward(x, w, dy, dx, dw []float64) {
	for i, v := range x {
		row := w[i*len(dy) : (i+1)*len(dy)]
		drow := dw[i*len(dy) : (i+1)*len(dy)]
		var sum float64
		for j, d := range dy {
			sum += row[j] * d
			drow[j] += v * d
		}
		dx[i] += sum
	}
}

// softmax normalizes logits in place and returns the two terms of logsumexp
// separately to avoid cancellation when evaluating the target loss.
func softmax(values []float64) (maximum, logSum float64) {
	maximum = values[0]
	for _, v := range values[1:] {
		if v > maximum {
			maximum = v
		}
	}
	var sum float64
	for i, v := range values {
		values[i] = math.Exp(v - maximum)
		sum += values[i]
	}
	for i := range values {
		values[i] /= sum
	}
	return maximum, math.Log(sum)
}

type tokenState struct {
	attentionInput, feedInput, outputInput normalized
	query, key, value, context             vector
	attention                              [Heads][Window]float64
	hidden                                 [Hidden]float64
}

// Each query can only see the keys and values in its own prefix.
func (s *tokenState) attend(prefix []tokenState, distance [Heads]float64) {
	scale := 1 / math.Sqrt(headWidth)
	for h := range Heads {
		start := h * headWidth
		probs := s.attention[h][:len(prefix)]
		for j := range prefix {
			var dot float64
			for k := start; k < start+headWidth; k++ {
				dot += s.query[k] * prefix[j].key[k]
			}
			probs[j] = dot*scale - distance[h]*float64(len(prefix)-1-j)
		}
		softmax(probs)
		for j, prob := range probs {
			for k := start; k < start+headWidth; k++ {
				s.context[k] += prob * prefix[j].value[k]
			}
		}
	}
}

// With one block, inference only needs keys and values for positions before
// the last query. Training requests every query, starting at position zero.
func encode(p *parameters, ids []int, firstQuery int, states *[Window]tokenState) {
	for t, id := range ids {
		s := &states[t]
		var x vector
		for i := range x {
			x[i] = p.token[id*Width+i] + p.position[t*Width+i]
		}
		s.attentionInput.apply(&x, p.beforeAttention)
		input := s.attentionInput.result[:]
		project(input, p.key, s.key[:])
		project(input, p.value, s.value[:])
		if t < firstQuery {
			continue
		}
		project(input, p.query, s.query[:])
		s.attend(states[:t+1], p.distance)
		project(s.context[:], p.mix, x[:])

		s.feedInput.apply(&x, p.beforeFeedForward)
		copy(s.hidden[:], p.upBias)
		project(s.feedInput.result[:], p.up, s.hidden[:])
		for i, v := range s.hidden {
			s.hidden[i] = math.Tanh(v)
		}
		for i := range x {
			x[i] += p.downBias[i]
		}
		project(s.hidden[:], p.down, x[:])
		s.outputInput.apply(&x, p.beforeOutput)
	}
}

func (s *tokenState) logits(p *parameters, output []float64) {
	copy(output, p.outputBias)
	project(s.outputInput.result[:], p.output, output)
}

func logits(weights []float64, vocab int, ids []int) []float64 {
	p := unpack(weights, vocab)
	var states [Window]tokenState
	encode(&p, ids, len(ids)-1, &states)
	probs := make([]float64, vocab)
	states[len(ids)-1].logits(&p, probs)
	return probs
}

func forward(weights []float64, vocab int, ids []int) []float64 {
	probs := logits(weights, vocab, ids)
	softmax(probs)
	return probs
}

type attentionGradient struct {
	query, key, value vector
}

func (s *tokenState) attentionBackward(prefix []tokenState, dContext *vector, grads []attentionGradient) {
	scale := 1 / math.Sqrt(headWidth)
	current := &grads[len(prefix)-1]
	for h := range Heads {
		start := h * headWidth
		for j, prob := range s.attention[h][:len(prefix)] {
			// The softmax Jacobian subtracts the probability-weighted
			// mean of dP. This equals dContext dotted with the context.
			var centered float64
			for k := start; k < start+headWidth; k++ {
				grads[j].value[k] += prob * dContext[k]
				centered += dContext[k] * (prefix[j].value[k] - s.context[k])
			}
			dDot := centered * prob * scale
			for k := start; k < start+headWidth; k++ {
				current.query[k] += dDot * prefix[j].key[k]
				grads[j].key[k] += dDot * s.query[k]
			}
		}
	}
}

// backward adds gradients for the sum of next-token losses. The caller
// supplies the shifted targets and chooses when to average or reset grad.
func backward(weights, grad []float64, vocab int, ids, targets []int) float64 {
	return backwardWithPrior(weights, grad, vocab, ids, targets, nil)
}

func addPrior(logits, bias []float64, previous int) {
	if len(bias) == 0 {
		return
	}
	start := previous * len(logits)
	for i := range logits {
		logits[i] += bias[start+i]
	}
}

func backwardWithPrior(weights, grad []float64, vocab int, ids, targets []int, bias []float64) float64 {
	p, g := unpack(weights, vocab), unpack(grad, vocab)
	var states [Window]tokenState
	encode(&p, ids, 0, &states)
	dLogits := make([]float64, vocab)
	var grads [Window]attentionGradient
	var loss float64

	// Later queries also contribute to earlier keys and values. Traversing
	// backwards completes these gradients before projecting them to inputs.
	for t := len(ids) - 1; t >= 0; t-- {
		s := &states[t]
		s.logits(&p, dLogits)
		addPrior(dLogits, bias, ids[t])
		targetLogit := dLogits[targets[t]]
		maximum, logSum := softmax(dLogits)
		loss += (maximum - targetLogit) + logSum
		dLogits[targets[t]]--
		for i, d := range dLogits {
			g.outputBias[i] += d
		}
		var dOutput, dx vector
		projectBackward(s.outputInput.result[:], p.output, dLogits, dOutput[:], g.output)
		s.outputInput.backward(p.beforeOutput, g.beforeOutput, &dOutput, &dx)

		var dHidden [Hidden]float64
		var dFeed vector
		projectBackward(s.hidden[:], p.down, dx[:], dHidden[:], g.down)
		for i, d := range dx {
			g.downBias[i] += d
		}
		for i, v := range s.hidden {
			dHidden[i] *= 1 - v*v
			g.upBias[i] += dHidden[i]
		}
		projectBackward(s.feedInput.result[:], p.up, dHidden[:], dFeed[:], g.up)
		s.feedInput.backward(p.beforeFeedForward, g.beforeFeedForward, &dFeed, &dx)

		var dContext, dAttention vector
		projectBackward(s.context[:], p.mix, dx[:], dContext[:], g.mix)
		s.attentionBackward(states[:t+1], &dContext, grads[:t+1])
		input := s.attentionInput.result[:]
		projectBackward(input, p.query, grads[t].query[:], dAttention[:], g.query)
		projectBackward(input, p.key, grads[t].key[:], dAttention[:], g.key)
		projectBackward(input, p.value, grads[t].value[:], dAttention[:], g.value)
		s.attentionInput.backward(p.beforeAttention, g.beforeAttention, &dAttention, &dx)
		for i, d := range dx {
			g.token[ids[t]*Width+i] += d
			g.position[t*Width+i] += d
		}
	}
	return loss
}
