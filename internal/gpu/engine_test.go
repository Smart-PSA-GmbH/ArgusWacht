// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package gpu

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"feuerwache.local/monitor/internal/transformer"
)

type answers [][]float32

func (a *answers) Logits(_ []float64, _ int, _ []int, ref func() []float64) []float64 {
	z := ref()
	next := make([]float32, len(z))
	for i, x := range z {
		next[i] = float32(x)
	}
	*a = append(*a, next)
	return z
}

type mockDevice struct {
	probe   answers
	compute func([]float32, int, []int32) ([]float32, error)
	closed  bool
}

func (d *mockDevice) Name() string { return "test-device" }
func (d *mockDevice) Close()       { d.closed = true }
func (d *mockDevice) Forward(w []float32, v int, ids []int32) ([]float32, error) {
	if len(d.probe) > 0 {
		y := d.probe[0]
		d.probe = d.probe[1:]
		return y, nil
	}
	return d.compute(w, v, ids)
}

func TestGPUSelectionAndFallback(t *testing.T) {
	dir := t.TempDir()
	var device *mockDevice
	starts := 0
	start := func(context.Context) (backend, error) {
		starts++
		switch starts {
		case 1:
			return nil, errNoGPU
		case 2:
			device = &mockDevice{compute: func(_ []float32, v int, _ []int32) ([]float32, error) { return make([]float32, v), nil }}
		default:
			device = &mockDevice{}
			transformer.CheckDevice(&device.probe)
		}
		return device, nil
	}
	e, err := newEngine(dir, start)
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	initial := e.Status()
	if starts != 0 || initial.Enabled || initial.Mode != "cpu" {
		t.Fatal("automatically started GPU")
	}
	try := func(want string) {
		t.Helper()
		if err := e.Configure(true, e.Status().Version); err != nil {
			t.Fatal(err)
		}
		e.probes.Wait()
		if s := e.Status(); s.Mode != want || !s.Enabled {
			t.Fatalf("status: %+v", s)
		}
	}
	try("fallback")
	if e.Status().Reason != errNoGPU.Error() || e.Configure(false, initial.Version) == nil {
		t.Fatal("lost diagnostic or stale preference accepted")
	}
	try("fallback")
	if !device.closed || e.Status().Reason != errMismatch.Error() {
		t.Fatal("incorrect logits accepted")
	}
	try("gpu")
	uploads := 0
	device.compute = func(w []float32, v int, ids []int32) ([]float32, error) {
		if len(w) > 0 {
			uploads++
		}
		return []float32{1, 2}, nil
	}
	ref := func() []float64 { return []float64{1, 2} }
	w := []float64{.25, .25}
	for range 2 {
		if !transformer.Matches(ref(), e.Logits(w, 2, []int{1}, ref)) {
			t.Fatal("bad result")
		}
	}
	if uploads != 1 || e.Status().Calls != 2 {
		t.Fatal("weights uploaded per event or incorrect calls")
	}
	device.compute = func([]float32, int, []int32) ([]float32, error) { return []float32{float32(math.NaN()), 1}, nil }
	if e.Logits(w, 2, []int{1}, ref) != nil || e.Status().Mode != "fallback" || !device.closed {
		t.Fatal("invalid values reached monitor")
	}
	e.Close()
	e2, err := newEngine(dir, start)
	if err != nil {
		t.Fatal(err)
	}
	defer e2.Close()
	e2.probes.Wait()
	if e2.Status().Mode != "gpu" {
		t.Fatal("preference not restored on startup")
	}
	if err = e2.Configure(false, e2.Status().Version); err != nil || !device.closed {
		t.Fatal("shutdown", err)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "gpu.json")); err != nil || strings.TrimSpace(string(b)) != "false" {
		t.Fatal("disable not persistent")
	}
}

func TestInterruptProbeAndTimeout(t *testing.T) {
	started := make(chan struct{})
	e, err := newEngine(t.TempDir(), func(ctx context.Context) (backend, error) {
		close(started)
		<-ctx.Done()
		return nil, errDriver
	})
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	if err = e.Configure(true, e.Status().Version); err != nil {
		t.Fatal(err)
	}
	<-started
	if e.Status().Mode != "checking" || e.Configure(true, e.Status().Version) == nil {
		t.Fatal("accepted simultaneous probe")
	}
	if err = e.Configure(false, e.Status().Version); err != nil {
		t.Fatal(err)
	}
	e.probes.Wait()
	if e.Status().Mode != "cpu" {
		t.Fatal("late response from cancelled probe")
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	dev := &mockDevice{compute: func([]float32, int, []int32) ([]float32, error) {
		select {
		case <-ctx.Done():
		case <-time.After(3 * time.Second):
			t.Error("did not abort stalled worker")
		}
		return nil, errDriver
	}}
	e.cancel = cancel
	e.active = &session{device: dev}
	e.status.Mode = "gpu"
	if e.Logits([]float64{1}, 2, []int{1}, nil) != nil || e.Status().Mode != "fallback" || !dev.closed {
		t.Fatal("did not use CPU on timeout")
	}
}

func TestWorkerFraming(t *testing.T) {
	var in, out bytes.Buffer
	d := &mockDevice{compute: func(w []float32, v int, ids []int32) ([]float32, error) {
		if v != 2 || len(w) != 2 || w[0] != .75 || len(ids) != 1 || ids[0] != 1 {
			t.Fatal("bad input")
		}
		return []float32{.5, .25}, nil
	}}
	for _, arg := range []any{[3]uint32{2, 1, 2}, []float32{.75, .625}, []int32{1}} {
		if err := binary.Write(&in, binary.LittleEndian, arg); err != nil {
			t.Fatal(err)
		}
	}
	if err := serve(d, &in, &out); err != nil {
		t.Fatal(err)
	}
	if line, _ := out.ReadString('\n'); line != "ok test-device\n" {
		t.Fatal(line)
	}
	var values [2]float32
	if err := binary.Read(&out, binary.LittleEndian, &values); err != nil || values != [2]float32{.5, .25} {
		t.Fatal("bad output", values)
	}
	for _, h := range [][3]uint32{{2, 1, 1 << 31}, {2, 17, 1}, {999999, 1, 1}} {
		in.Reset()
		if err := binary.Write(&in, binary.LittleEndian, h); err != nil {
			t.Fatal(err)
		}
		if !errors.Is(serve(d, &in, &out), errDriver) {
			t.Fatal("oversized request accepted")
		}
	}
}
