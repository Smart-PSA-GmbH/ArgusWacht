// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package opencl

import (
	"errors"
	"math"
	"os"
	"slices"
	"testing"
	"unsafe"

	"feuerwache.local/monitor/internal/transformer"
)

func TestStub(t *testing.T) {
	if !Supported {
		if d, err := Open(); d != nil || err != ErrUnavailable {
			t.Fatal("CPU-only build attempted driver access", err)
		}
	}
}

func TestMissingEntryPoint(t *testing.T) {
	unloaded := 0
	a, err := bind(func(string) (uintptr, error) { return 0, errors.New("driver detail") }, nil, func() { unloaded++ })
	if a != nil || err != ErrUnavailable || unloaded != 1 {
		t.Fatalf("unavailable driver: %v, releases: %d", err, unloaded)
	}
}

func TestGPURetryAndRelease(t *testing.T) {
	// A CPU, a GPU without a compiler, a failed build and a working GPU.
	// No platform driver is needed for this test.
	var count uint32
	var attempts, releases []uintptr
	release := func(id uintptr) int32 { releases = append(releases, id); return 0 }
	var buffers uintptr
	a := &api{
		platforms: func(_ uint32, p *uintptr, n *uint32) int32 { *p, *n = 100, 1; return 0 },
		devices: func(p uintptr, kind uint64, num uint32, dev *uintptr, n *uint32) int32 {
			if p != 100 || kind != deviceGPU || num < count {
				t.Fatal("wrong GPU filter")
			}
			*n = count
			copy(unsafe.Slice(dev, count), []uintptr{1, 2, 3, 4})
			return 0
		},
		info: func(id uintptr, query uint32, n uintptr, out unsafe.Pointer, _ *uintptr) int32 {
			switch query {
			case deviceType:
				*(*uint64)(out) = deviceGPU
				if id == 1 {
					*(*uint64)(out) = deviceCPU
				}
			case deviceAvailable, deviceCompiler:
				if query != deviceCompiler || id != 2 {
					*(*uint32)(out) = 1
				}
			case deviceName:
				copy(unsafe.Slice((*byte)(out), n), " Example GPU\n\x00")
			default:
				t.Fatal("unexpected device query")
			}
			return 0
		},
		context: func(_ *uintptr, _ uint32, id *uintptr, _, _ uintptr, _ *int32) uintptr {
			attempts = append(attempts, *id)
			return 10 + *id
		},
		queue:   func(_ uintptr, id uintptr, _ uint64, _ *int32) uintptr { return 20 + id },
		program: func(ctx uintptr, _ uint32, _ **byte, _ *uintptr, _ *int32) uintptr { return 20 + ctx },
		build: func(_ uintptr, _ uint32, id *uintptr, _ string, _, _ uintptr) int32 {
			if *id == 3 {
				return -11
			}
			return 0
		},
		kernel:         func(uintptr, string, *int32) uintptr { return 44 },
		groupInfo:      func(_, _ uintptr, _ uint32, _ uintptr, n, _ *uintptr) int32 { *n = 32; return 0 },
		buffer:         func(uintptr, uint64, uintptr, uintptr, *int32) uintptr { buffers++; return 50 + buffers },
		setArg:         func(uintptr, uint32, uintptr, unsafe.Pointer) int32 { return 0 },
		finish:         func(uintptr) int32 { return 0 },
		releaseContext: release, releaseQueue: release, releaseProgram: release, releaseKernel: release, releaseBuffer: release,
		unload: func() { release(0) },
	}
	count = 1
	if d, err := a.findGPU(); err != ErrNoGPU || d != nil {
		t.Fatal("CPU accepted", err)
	}
	count = 2
	if d, err := a.findGPU(); err != ErrBuild || d != nil {
		t.Fatal("missing compiler accepted", err)
	}
	count = 4
	d, err := a.findGPU()
	if err != nil || d.Name() != "Example GPU" || !slices.Equal(attempts, []uintptr{3, 4}) {
		t.Fatal("retry failed", err, attempts)
	}
	d.Close()
	d.Close()
	if !slices.Equal(releases, []uintptr{33, 23, 13, 53, 52, 51, 44, 34, 24, 14, 0}) {
		t.Fatal("resource leak or double release", releases)
	}
}

func TestBoundsAndFailedUpload(t *testing.T) {
	d := &Device{api: &api{}, vocab: 3}
	bad := make([]float32, weightCount(2))
	bad[0] = float32(math.NaN())
	for _, tt := range []struct {
		w []float32
		v int
		i []int32
	}{
		{nil, 2, []int32{0}},
		{nil, 3, nil},
		{nil, 3, []int32{-1}},
		{nil, 3, []int32{3}},
		{nil, 3, make([]int32, maxWindow+1)},
		{[]float32{}, 3, []int32{0}},
		{bad, 2, []int32{0}},
		{make([]float32, weightCount(1)), 1, []int32{0}},
		{make([]float32, weightCount(maxVocab+1)), maxVocab + 1, []int32{0}},
	} {
		if got, err := d.Forward(tt.w, tt.v, tt.i); got != nil || err != ErrInput {
			t.Fatal("invalid request reached the driver", err)
		}
	}
	d.api.write = func(uintptr, uintptr, uint32, uintptr, uintptr, unsafe.Pointer, uint32, uintptr, uintptr) int32 {
		return -1
	}
	if _, err := d.Forward(make([]float32, weightCount(3)), 3, []int32{0}); err != ErrExecution {
		t.Fatal(err)
	}
	if _, err := d.Forward(nil, 3, []int32{0}); err != ErrInput {
		t.Fatal("failed upload did not invalidate cache", err)
	}
}

type testDevice struct {
	t *testing.T
	d *Device
}

func (a testDevice) Logits(weights []float64, vocab int, ids []int, ref func() []float64) []float64 {
	a.t.Helper()
	var upload []float32
	if a.d.vocab != vocab {
		upload = make([]float32, len(weights))
		for i, w := range weights {
			upload[i] = float32(w)
		}
	}
	input := make([]int32, len(ids))
	for i, x := range ids {
		input[i] = int32(x)
	}
	output, err := a.d.Forward(upload, vocab, input)
	if err != nil {
		a.t.Fatal(err)
	}
	got := make([]float64, len(output))
	want := ref()
	var delta float64
	for i, x := range output {
		got[i] = float64(x)
		delta = max(delta, math.Abs(got[i]-want[i]))
	}
	a.t.Logf("context=%d GPU logits=%d max|CPU-GPU|=%.8g", len(input), len(output), delta)
	return got
}

// Explicit opt-in runs native driver code and must fail if no GPU is usable.
func TestHardware(t *testing.T) {
	if os.Getenv("ARGUSWACHT_TEST_OPENCL") != "1" {
		t.Skip("set ARGUSWACHT_TEST_OPENCL=1 on an OpenCL GPU host")
	}
	d, err := Open()
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	t.Log("OpenCL GPU:", d.Name())
	if !transformer.CheckDevice(testDevice{t, d}) {
		t.Fatal("OpenCL and CPU disagree")
	}
	for _, v := range []int{maxVocab, 2} {
		w := make([]float32, weightCount(v))
		for i := range v {
			w[len(w)-v+i] = float32(i + 1)
		}
		got, err := d.Forward(w, v, []int32{int32(v - 1)})
		if err != nil || len(got) != v {
			t.Fatal("model replacement", v, err)
		}
		for i := range v {
			if got[i] != float32(i+1) {
				t.Fatalf("vocab=%d logit[%d]=%v", v, i, got[i])
			}
		}
	}
	d.Close()
	if _, err := d.Forward(nil, 2, []int32{1}); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
}
