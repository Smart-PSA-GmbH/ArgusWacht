// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package transformer

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"strings"
	"sync"
	"testing"
)

const sample = "ssh.login.failed ssh.login.ok\nkeycloak.login.ok php.roster_read.ok java.roster_export.ok\n"

func trainSample(t *testing.T) (*Model, Stats) {
	t.Helper()
	m, stats, err := Train(context.Background(), strings.NewReader(strings.Repeat(sample, 5)), 10, 42)
	if err != nil {
		t.Fatal(err)
	}
	return m, stats
}

func serialize(t *testing.T, model *Model) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := model.Save(&buf); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestTrainLossAndDeterminism(t *testing.T) {
	m, s := trainSample(t)
	if s.Sequences != 10 || s.Tokens != 25 || s.Vocabulary != 5 || s.Parameters != parameterCount(5) || !(s.After < s.Before) {
		t.Fatalf("unexpected training result %+v", s)
	}
	// Recompute both means from individual next-event probabilities. The
	// shorter session contributes one prediction and the longer contributes two.
	mean := func(model *Model) float64 {
		var nll float64
		for _, line := range strings.Split(strings.TrimSpace(sample), "\n") {
			row := strings.Fields(line)
			for i := 1; i < len(row); i++ {
				p, ok := model.Score(row[:i], row[i])
				if !ok || !(p > 0 && p <= 1) {
					t.Fatalf("invalid probability %g", p)
				}
				nll -= math.Log(p)
			}
		}
		return nll / 3
	}
	initial := &Model{tokens: m.tokens, ids: m.ids, weights: initialize(s.Vocabulary, 42)}
	if math.Abs(mean(initial)-s.Before) > 1e-12 || math.Abs(mean(m)-s.After) > 1e-12 {
		t.Fatalf("wrong mean cross-entropy %+v", s)
	}
	again, stats := trainSample(t)
	if s != stats || !bytes.Equal(serialize(t, m), serialize(t, again)) {
		t.Fatal("same seed produced different results")
	}
}

func TestScoreKnownSuffix(t *testing.T) {
	m, _ := trainSample(t)
	const login, read, unknown = "keycloak.login.ok", "php.roster_read.ok", "html.asset_verified.ok"
	for _, test := range []struct {
		history []string
		next    string
	}{
		{nil, login}, {[]string{login}, unknown}, {[]string{login, unknown}, read},
	} {
		if p, ok := m.Score(test.history, test.next); ok || p != 0 {
			t.Fatalf("did not abstain for %+v", test)
		}
	}
	p, ok := m.Score([]string{login}, read)
	if !ok {
		t.Fatal("abstained on known transition")
	}
	if q, ok := m.Score([]string{read, unknown, login}, read); !ok || p != q {
		t.Fatal("used context across an unknown event")
	}
	history := strings.Fields(strings.Repeat(login+" ", Window))
	p, ok = m.Score(history, read)
	if q, known := m.Score(append([]string{read}, history...), read); !known || !ok || q != p {
		t.Fatal("history window not respected")
	}
}

func TestModelRoundTripAndConcurrentInference(t *testing.T) {
	m, _ := trainSample(t)
	data := serialize(t, m)
	loaded, err := Load(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	history := []string{"keycloak.login.ok", "php.roster_read.ok"}
	const next = "java.roster_export.ok"
	want, ok := m.Score(history, next)
	if !ok || loaded.ContextSize() != Window || loaded.Name() == "" {
		t.Fatal("missing score or model metadata")
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if got, known := loaded.Score(history, next); !known || got != want {
				t.Errorf("score changed after loading from %g to %g", want, got)
			}
		}()
	}
	wg.Wait()
	if !bytes.Equal(data, serialize(t, loaded)) {
		t.Fatal("model bytes changed after scoring")
	}
}

func TestTrainingInput(t *testing.T) {
	var many strings.Builder
	for i := range maxVocabulary {
		fmt.Fprintf(&many, "ssh.login.ok java.action%d.ok\n", i)
	}
	for i, data := range []string{"", "ssh.login.ok", "ssh.login.ok ssh.login.ok", "ssh.login.ok\tssh.login.failed",
		"ssh.login.ok java.invalid", "ssh.login.ok java..ok", "ssh.login.ok java.get.extra.ok",
		"ssh.login.ok PHP.read.ok", "ssh.login.ok java.get.success", "ssh.login.ok user@example.org",
		strings.Repeat("x", 8192), strings.Repeat("ssh.login.ok ", Window+1) + "ssh.login.failed", many.String()} {
		if _, _, err := Train(context.Background(), strings.NewReader(data), 1, 0); err == nil {
			t.Errorf("invalid input %d accepted", i)
		}
	}
	for _, epochs := range []int{0, maxEpochs + 1} {
		if _, _, err := Train(context.Background(), strings.NewReader(sample), epochs, 0); err == nil {
			t.Errorf("accepted %d epochs", epochs)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := Train(ctx, strings.NewReader(sample), 1, 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled: %v", err)
	}
	if _, _, err := Train(context.Background(), nil, 1, 0); err == nil {
		t.Fatal("nil training data accepted")
	}
}

type shortWriter struct{}

func (shortWriter) Write(p []byte) (int, error) { return len(p) - 1, nil }

func TestReadableJSONAndProvenance(t *testing.T) {
	m, stats := trainSample(t)
	data := serialize(t, m)
	var f modelFile
	if err := json.Unmarshal(data, &f); err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(data, []byte("\n  \"architecture\": {\n")) || f.Copyright != "Copyright (c) 2026 Smart PSA GmbH" || f.License != "SPDX-License-Identifier: MIT" {
		t.Fatal("expected indented JSON with copyright and license")
	}
	digest := sha256.Sum256([]byte(strings.Repeat(sample, 5)))
	if f.Training != (trainingInfo{Epochs: 10, Seed: 42, DataSHA256: fmt.Sprintf("%x", digest), Sequences: 10, Tokens: 25}) {
		t.Fatalf("unexpected training metadata %+v", f.Training)
	}
	if f.Architecture != m.architecture() || len(f.Tensors) != 18 || !slices.Equal(f.Vocabulary, m.tokens) || f.ParameterCount != stats.Parameters {
		t.Fatal("missing architecture, vocabulary or tensors")
	}
	var weights []float64
	names := make(map[string]bool)
	for _, tensor := range f.Tensors {
		size := 1
		for _, d := range tensor.Shape {
			size *= d
		}
		if tensor.Name == "" || names[tensor.Name] || size != len(tensor.Values) {
			t.Fatalf("invalid tensor %q", tensor.Name)
		}
		names[tensor.Name] = true
		weights = append(weights, tensor.Values...)
	}
	if !slices.Equal(weights, m.weights) {
		t.Fatal("weights differ in JSON")
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, data); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(&compact); err != nil {
		t.Fatalf("compact JSON: %v", err)
	}
}

func TestModelIOErrors(t *testing.T) {
	m, _ := trainSample(t)
	if !errors.Is(m.Save(shortWriter{}), io.ErrShortWrite) {
		t.Fatal("short write not reported")
	}
	raw := serialize(t, m)
	for _, data := range [][]byte{nil, raw[:10], append(bytes.Clone(raw), '0'), make([]byte, maxModelBytes+1),
		bytes.Replace(raw, []byte(`"seed": 42`), []byte(`"seed": 13`), 1),
		bytes.Replace(raw, []byte(`"seed": 42`), []byte(`"seed": 42, "seed": 42`), 1),
		bytes.Replace(raw, []byte(`"seed": 42`), []byte(`"seed": 42, "extra": 0`), 1),
	} {
		if _, err := Load(bytes.NewReader(data)); err == nil {
			t.Fatal("invalid model accepted")
		}
	}
	var f modelFile
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	f.Tensors[0].Values[0]++
	data, err := json.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Load(bytes.NewReader(data)); err == nil || !strings.Contains(err.Error(), "Prüfsumme") {
		t.Fatalf("weight change without updated checksum: %v", err)
	}
}

// Recompute a matching checksum to test structural validation separately.
func TestRejectInvalidJSONModelStructure(t *testing.T) {
	m, _ := trainSample(t)
	raw := serialize(t, m)
	for name, mutate := range map[string]func(*modelFile){
		"architecture":    func(f *modelFile) { f.Architecture.Width++ },
		"vocabulary":      func(f *modelFile) { f.Vocabulary = make([]string, maxVocabulary+1) },
		"duplicate token": func(f *modelFile) { f.Vocabulary[0] = f.Vocabulary[1] },
		"invalid token":   func(f *modelFile) { f.Vocabulary[0] = "unknown" },
		"digest":          func(f *modelFile) { f.Training.DataSHA256 = strings.Repeat("x", 64) },
		"epochs":          func(f *modelFile) { f.Training.Epochs = 0 },
		"counts":          func(f *modelFile) { f.Training.Tokens = 1 },
		"parameter count": func(f *modelFile) { f.ParameterCount++ },
		"missing tensor":  func(f *modelFile) { f.Tensors = f.Tensors[:1] },
		"wrong order":     func(f *modelFile) { f.Tensors[4], f.Tensors[5] = f.Tensors[5], f.Tensors[4] },
		"shape":           func(f *modelFile) { f.Tensors[0].Shape[1]++ },
		"wrong length":    func(f *modelFile) { f.Tensors[0].Values = f.Tensors[0].Values[:3] },
		"extreme weight":  func(f *modelFile) { f.Tensors[0].Values[0] = math.MaxFloat64 },
	} {
		t.Run(name, func(t *testing.T) {
			var f modelFile
			if err := json.Unmarshal(raw, &f); err != nil {
				t.Fatal(err)
			}
			mutate(&f)
			var err error
			f.Checksum, err = f.checksum()
			if err != nil {
				t.Fatal(err)
			}
			data, err := json.Marshal(f)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := Load(bytes.NewReader(data)); err == nil {
				t.Fatal("malformed model accepted")
			}
		})
	}
}

func TestRawTrainingBytesAndExactWeights(t *testing.T) {
	input := strings.ReplaceAll(sample, "\n", "\r\n") + "\r\n"
	m, _, err := Train(context.Background(), strings.NewReader(input), 1, math.MaxInt64)
	if err != nil {
		t.Fatal(err)
	}
	copy(m.weights, []float64{math.SmallestNonzeroFloat64, math.Copysign(0, -1), math.Nextafter(1, 2)})
	got, err := Load(bytes.NewReader(serialize(t, m)))
	if err != nil {
		t.Fatal(err)
	}
	if got.training.DataSHA256 != fmt.Sprintf("%x", sha256.Sum256([]byte(input))) || got.training.Seed != math.MaxInt64 {
		t.Fatal("seed or digest changed")
	}
	for i, v := range m.weights {
		if math.Float64bits(got.weights[i]) != math.Float64bits(v) {
			t.Fatalf("rounding at weight %d", i)
		}
	}
	for _, v := range []float64{math.NaN(), math.Inf(1)} {
		m.weights[0] = v
		if err := m.Save(io.Discard); err == nil {
			t.Fatal("nonfinite weight written")
		}
	}
}
