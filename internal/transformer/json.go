// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package transformer

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
)

const (
	maxModelBytes  = 3 << 20
	modelFormat    = "smart-psa-event-transformer-v1"
	siteFormat     = "smart-psa-event-transformer-v2"
	modelCopyright = "Copyright (c) 2026 Smart PSA GmbH"
	modelLicense   = "SPDX-License-Identifier: MIT"
)

type architecture struct {
	Name       string `json:"name"`
	Layers     int    `json:"layers"`
	Window     int    `json:"window"`
	Width      int    `json:"width"`
	Heads      int    `json:"heads"`
	Hidden     int    `json:"hidden"`
	Causal     bool   `json:"causal"`
	Activation string `json:"activation"`
	Precision  string `json:"precision"`
	Layout     string `json:"layout"`
}

type trainingInfo struct {
	Epochs     int    `json:"epochs"`
	Seed       int64  `json:"seed"`
	DataSHA256 string `json:"data_sha256"`
	Sequences  int    `json:"sequences"`
	Tokens     int    `json:"tokens"`
}

type tensor struct {
	Name   string    `json:"name"`
	Shape  []int     `json:"shape"`
	Values []float64 `json:"values"`
}

type modelFile struct {
	Format         string       `json:"format"`
	Copyright      string       `json:"copyright"`
	License        string       `json:"license"`
	Architecture   architecture `json:"architecture"`
	Training       trainingInfo `json:"training"`
	Vocabulary     []string     `json:"vocabulary"`
	ParameterCount int          `json:"parameter_count"`
	Tensors        []tensor     `json:"tensors"`
	Transitions    []float64    `json:"transition_log_bias,omitempty"`
	Checksum       string       `json:"checksum_sha256,omitempty"`
}

func (m *Model) architecture() architecture {
	return architecture{
		Name: m.Name(), Layers: 1, Window: Window, Width: Width, Heads: Heads, Hidden: Hidden,
		Causal: true, Activation: "tanh", Precision: "float64", Layout: "row-major",
	}
}

// Views into unpack's slices keep the JSON labels aligned with inference.
func (m *Model) tensors() []tensor {
	vocab := len(m.tokens)
	p := unpack(m.weights, vocab)
	return []tensor{
		{"embedding.token", []int{vocab, Width}, p.token},
		{"embedding.position", []int{Window, Width}, p.position},
		{"attention.norm.gain", []int{Width}, p.beforeAttention.gain},
		{"attention.norm.bias", []int{Width}, p.beforeAttention.bias},
		{"attention.query", []int{Width, Width}, p.query},
		{"attention.key", []int{Width, Width}, p.key},
		{"attention.value", []int{Width, Width}, p.value},
		{"attention.mix", []int{Width, Width}, p.mix},
		{"feed_forward.norm.gain", []int{Width}, p.beforeFeedForward.gain},
		{"feed_forward.norm.bias", []int{Width}, p.beforeFeedForward.bias},
		{"feed_forward.up", []int{Width, Hidden}, p.up},
		{"feed_forward.up_bias", []int{Hidden}, p.upBias},
		{"feed_forward.down", []int{Hidden, Width}, p.down},
		{"feed_forward.down_bias", []int{Width}, p.downBias},
		{"output.norm.gain", []int{Width}, p.beforeOutput.gain},
		{"output.norm.bias", []int{Width}, p.beforeOutput.bias},
		{"output.weight", []int{Width, vocab}, p.output},
		{"output.bias", []int{vocab}, p.outputBias},
	}
}

// SHA-256 covers the compact JSON representation without the checksum field.
// This detects accidental corruption. It does not authenticate the publisher.
func (f modelFile) checksum() (string, error) {
	f.Checksum = ""
	compact, err := json.Marshal(f)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(compact)
	return hex.EncodeToString(sum[:]), nil
}

func (m *Model) Save(w io.Writer) error {
	if m == nil || w == nil || len(m.tokens) < 2 || len(m.tokens) > maxVocabulary {
		return errors.New("Modell kann nicht gespeichert werden")
	}
	format, count := modelFormat, parameterCount(len(m.tokens))
	if m.transitions != nil {
		format = siteFormat
		count += Heads
	}
	if len(m.weights) != count {
		return errors.New("ungültige Parameterzahl")
	}
	f := modelFile{
		Format: format, Copyright: modelCopyright, License: modelLicense,
		Architecture: m.architecture(), Training: m.training, Vocabulary: m.tokens,
		ParameterCount: parameterCount(len(m.tokens)), Tensors: m.tensors(), Transitions: m.transitions,
	}
	var err error
	f.Checksum, err = f.checksum()
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if len(data) > maxModelBytes {
		return errors.New("Modell überschreitet die maximale Größe")
	}
	n, err := w.Write(data)
	if err == nil && n != len(data) {
		return io.ErrShortWrite
	}
	return err
}

func Load(r io.Reader) (*Model, error) {
	if r == nil {
		return nil, errors.New("Modelldaten fehlen")
	}
	raw, err := io.ReadAll(io.LimitReader(r, maxModelBytes+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > maxModelBytes {
		return nil, errors.New("Modell überschreitet die maximale Größe")
	}
	var f modelFile
	if err := json.Unmarshal(raw, &f); err != nil {
		return nil, errors.New("ungültige JSON-Modelldatei")
	}
	m, err := f.model()
	if err != nil {
		return nil, err
	}
	// Permit indentation changes, while rejecting duplicate or missing keys,
	// unknown fields and nulls that encoding/json would silently coerce to 0.
	var compact bytes.Buffer
	canonical, err := json.Marshal(f)
	if err != nil || json.Compact(&compact, raw) != nil || !bytes.Equal(canonical, compact.Bytes()) {
		return nil, errors.New("Modelldatei weicht vom kanonischen JSON-Format ab")
	}
	checksum, err := f.checksum()
	if err != nil || f.Checksum != checksum {
		return nil, errors.New("Prüfsumme des Modells stimmt nicht")
	}
	return m, nil
}

func (t trainingInfo) valid(vocab int) bool {
	if t.Epochs < 1 || t.Epochs > maxEpochs || t.Sequences < 1 || t.Sequences > MaxSequences {
		return false
	}
	if t.Tokens < 2*t.Sequences || t.Tokens > t.Sequences*(Window+1) || t.Tokens < vocab {
		return false
	}
	if len(t.DataSHA256) != 2*sha256.Size {
		return false
	}
	_, err := hex.DecodeString(t.DataSHA256)
	return err == nil
}

func (f modelFile) model() (*Model, error) {
	m := &Model{tokens: f.Vocabulary, training: f.Training}
	if (f.Format != modelFormat && f.Format != siteFormat) || (f.Format == siteFormat) != (f.Transitions != nil) || f.Copyright != modelCopyright || f.License != modelLicense || f.Architecture != m.architecture() {
		return nil, errors.New("unbekanntes Modellformat oder abweichende Architektur")
	}
	vocab := len(m.tokens)
	if vocab < 2 || vocab > maxVocabulary || f.ParameterCount != parameterCount(vocab) {
		return nil, errors.New("ungültige Größe des Wortschatzes oder Anzahl der Parameter")
	}
	if !f.Training.valid(vocab) {
		return nil, errors.New("ungültige Trainingsangaben")
	}
	if f.Transitions != nil {
		if vocab > siteVocabulary || len(f.Transitions) != vocab*vocab {
			return nil, errors.New("ungültige Größe der Übergangsmatrix")
		}
		for _, x := range f.Transitions {
			if !(x >= 0 && x <= math.Log1p(siteSessions*Window*siteVocabulary)) {
				return nil, errors.New("ungültiger Übergangswert")
			}
		}
		m.transitions = f.Transitions
	}
	m.ids = make(map[string]int, vocab)
	for id, token := range m.tokens {
		if _, exists := m.ids[token]; exists || !ValidToken(token) {
			return nil, errors.New("ungültiges oder doppeltes Ereignis im Wortschatz")
		}
		m.ids[token] = id
	}
	m.weights = make([]float64, f.ParameterCount)
	if f.Format == siteFormat {
		m.weights = withDistance(m.weights)
	}
	expected := m.tensors()
	if len(f.Tensors) != len(expected) {
		return nil, errors.New("ungültige Anzahl der Tensoren")
	}
	for i, want := range expected {
		got := f.Tensors[i]
		if got.Name != want.Name || !slices.Equal(got.Shape, want.Shape) || len(got.Values) != len(want.Values) {
			return nil, fmt.Errorf("ungültiger Tensor %s", want.Name)
		}
		for _, value := range got.Values {
			if math.IsNaN(value) || math.Abs(value) > 1e4 {
				return nil, errors.New("ungültiger Modellparameter")
			}
		}
		copy(want.Values, got.Values)
	}
	return m, nil
}
