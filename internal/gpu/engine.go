// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package gpu

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"sync"
	"time"

	"feuerwache.local/monitor/internal/transformer"
)

type Status struct {
	Available bool   `json:"available"`
	Enabled   bool   `json:"enabled"`
	Mode      string `json:"mode"`
	Device    string `json:"device,omitempty"`
	Reason    string `json:"reason,omitempty"`
	Version   string `json:"version"`
	Calls     uint64 `json:"calls"`
}

type Engine struct {
	mu     sync.Mutex
	status Status
	path   string
	closed bool
	start  func(context.Context) (backend, error)
	cancel context.CancelFunc
	active *session
	probes sync.WaitGroup
}

type session struct {
	device  backend
	weights *float64
	err     error
}

// All calls on a session are serialized. Weights are immutable, so the first
// element identifies a model while also preventing address reuse.
func (s *session) Logits(weights []float64, vocab int, ids []int, reference func() []float64) []float64 {
	if s.err != nil || len(weights) == 0 {
		return nil
	}
	var w []float32
	if s.weights != &weights[0] {
		w = make([]float32, len(weights))
		for i, x := range weights {
			w[i] = float32(x)
		}
	}
	h := make([]int32, len(ids))
	for i, x := range ids {
		h[i] = int32(x)
	}
	z, err := s.device.Forward(w, vocab, h)
	if err != nil || len(z) != vocab {
		s.err = errDriver
		return nil
	}
	y := make([]float64, vocab)
	for i, v := range z {
		y[i] = float64(v)
		if math.IsNaN(y[i]) || math.IsInf(y[i], 0) {
			s.err = errMismatch
			return nil
		}
	}
	// In addition to the synthetic device check, verify the first real
	// projection after each replacement of the trained weights.
	if w != nil && !transformer.Matches(reference(), y) {
		s.err = errMismatch
		return nil
	}
	s.weights = &weights[0]
	return y
}

func New(state string) (*Engine, error) { return newEngine(state, launch) }

func newEngine(state string, start func(context.Context) (backend, error)) (*Engine, error) {
	e := &Engine{path: filepath.Join(state, "gpu.json"), start: start, status: Status{Available: true, Version: rand.Text(), Mode: "cpu"}}
	info, err := os.Lstat(e.path)
	if errors.Is(err, os.ErrNotExist) {
		return e, nil
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() > 1024 {
		return nil, errors.New("Ungültige GPU-Einstellung")
	}
	body, err := os.ReadFile(e.path)
	if err != nil {
		return nil, err
	}
	var enabled *bool
	if err := json.Unmarshal(body, &enabled); err != nil || enabled == nil {
		return nil, errors.New("Ungültige GPU-Einstellung")
	}
	if *enabled {
		e.switchLocked(true)
	}
	return e, nil
}

func (e *Engine) Status() Status {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.status
}

func (e *Engine) Configure(enabled bool, version string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed || version != e.status.Version || enabled && e.status.Mode == "checking" {
		return errors.New("GPU-Status geändert. Bitte neu laden.")
	}
	if err := e.save(enabled); err != nil {
		return errors.New("GPU-Einstellung konnte nicht gespeichert werden.")
	}
	e.switchLocked(enabled)
	return nil
}

func (e *Engine) save(enabled bool) error {
	tmp, err := os.CreateTemp(filepath.Dir(e.path), ".gpu-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	err = json.NewEncoder(tmp).Encode(enabled)
	if err == nil {
		err = tmp.Sync()
	}
	if err = errors.Join(err, tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), e.path)
}

func (e *Engine) stopLocked() {
	if e.cancel != nil {
		e.cancel()
		e.cancel = nil
	}
	if e.active != nil {
		e.active.device.Close()
		e.active = nil
	}
}

func (e *Engine) switchLocked(enabled bool) {
	e.stopLocked()
	e.status = Status{Available: true, Mode: "cpu", Enabled: enabled, Version: rand.Text()}
	if !enabled {
		return
	}
	e.status.Mode = "checking"
	ctx, cancel := context.WithCancel(context.Background())
	e.cancel = cancel
	e.probes.Add(1)
	go e.probe(ctx, cancel, e.status.Version)
}

func (e *Engine) probe(ctx context.Context, cancel context.CancelFunc, version string) {
	defer e.probes.Done()
	timer := time.AfterFunc(20*time.Second, cancel)
	dev, err := e.start(ctx)
	s := &session{device: dev}
	if err == nil && !transformer.CheckDevice(s) {
		err = s.err
		if err == nil {
			err = errMismatch
		}
	}
	if !timer.Stop() || ctx.Err() != nil {
		err = errDriver
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed || version != e.status.Version || err != nil {
		cancel()
		if dev != nil {
			dev.Close()
		}
		if !e.closed && version == e.status.Version {
			e.status.Mode, e.status.Version, e.status.Reason = "fallback", rand.Text(), err.Error()
		}
		return
	}
	e.active = s
	e.status.Mode, e.status.Device, e.status.Version = "gpu", deviceName(dev.Name()), rand.Text()
	if child, ok := dev.(*process); ok {
		go e.watch(child)
	}
}

// An idle driver can exit between events. Reflect that in the console
// immediately, without waiting for a prediction request.
func (e *Engine) watch(child *process) {
	<-child.exited
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.active != nil && e.active.device == child {
		e.stopLocked()
		e.status.Mode, e.status.Version, e.status.Reason = "fallback", rand.Text(), errDriver.Error()
	}
}

// Cancel a stalled worker. Later events use the CPU until a retry.
func (e *Engine) Logits(weights []float64, vocab int, ids []int, reference func() []float64) []float64 {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.active == nil {
		return nil
	}
	timer := time.AfterFunc(250*time.Millisecond, e.cancel)
	out := e.active.Logits(weights, vocab, ids, reference)
	if !timer.Stop() || e.active.err != nil {
		reason := e.active.err
		if reason == nil {
			reason = errDriver
		}
		e.stopLocked()
		e.status.Mode, e.status.Version, e.status.Reason = "fallback", rand.Text(), reason.Error()
		return nil
	}
	e.status.Calls++
	return out
}

// Clear releases cached site weights when the administrator erases a model.
func (e *Engine) Clear() {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.closed && e.active != nil {
		e.switchLocked(true)
	}
}
func (e *Engine) Close() {
	e.mu.Lock()
	e.closed = true
	e.stopLocked()
	e.mu.Unlock()
	e.probes.Wait()
}

// Check exercises the same isolated worker as the service without opening
// the site's private state directory or reading operational weights.
func Check(ctx context.Context) (string, error) {
	e := &Engine{start: launch}
	e.switchLocked(true)
	defer e.Close()
	done := make(chan struct{})
	go func() { e.probes.Wait(); close(done) }()
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case <-done:
		s := e.Status()
		if s.Mode != "gpu" {
			return "", errors.New(s.Reason)
		}
		return s.Device, nil
	}
}
