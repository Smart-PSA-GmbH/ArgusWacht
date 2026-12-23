// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

// Package opencl runs the event transformer's forward pass on an OpenCL
// GPU. It is intended for a dedicated worker with serial requests.
package opencl

import (
	"bytes"
	"errors"
	"math"
	"runtime"
	"strings"
	"unicode"
	"unsafe"

	"feuerwache.local/monitor/internal/gpu/kernel"
)

var (
	ErrUnavailable = errors.New("OpenCL-Treiber nicht verfügbar")
	ErrNoGPU       = errors.New("keine verfügbare OpenCL-GPU")
	ErrBuild       = errors.New("OpenCL-Kernel konnte nicht erstellt werden")
	ErrInput       = errors.New("ungültige Eingabedaten für OpenCL")
	ErrExecution   = errors.New("OpenCL-Berechnung fehlgeschlagen")
)

const (
	deviceNotFound   = -1
	platformNotFound = -1001
	deviceCPU        = 1 << 1
	deviceGPU        = 1 << 2
	deviceType       = 0x1000
	deviceAvailable  = 0x1027
	deviceCompiler   = 0x1028
	deviceName       = 0x102b
	contextPlatform  = 0x1084
	kernelGroupSize  = 0x11b0
	writeOnly        = 1 << 1
	readOnly         = 1 << 2
	blocking         = 1

	maxVocab  = 1024
	maxWindow = 16
	groupSize = 32
	heads     = 4
)

// Float count of the v1 model's packed embeddings, attention, feed-forward,
// normalization and output tensors (width 24, hidden dimension 48).
func weightCount(vocab int) int { return 5208 + 49*vocab }

type Device struct {
	api                         *api
	name                        string
	ctx, queue, program, kernel uintptr
	weights, ids, logits        uintptr
	vocab                       int
}

func (d *Device) Name() string { return d.name }

func Open() (*Device, error) {
	a, err := load()
	if err != nil {
		return nil, err
	}
	d, err := a.findGPU()
	if err != nil {
		a.unload()
		return nil, err
	}
	return d, nil
}

func (a *api) findGPU() (*Device, error) {
	var platforms [16]uintptr
	var n uint32
	rc := a.platforms(uint32(len(platforms)), &platforms[0], &n)
	if rc == platformNotFound {
		return nil, ErrNoGPU
	}
	if rc != 0 {
		return nil, ErrUnavailable
	}
	reason := ErrNoGPU
	for _, platform := range platforms[:min(int(n), len(platforms))] {
		var ids [32]uintptr
		var count uint32
		rc := a.devices(platform, deviceGPU, uint32(len(ids)), &ids[0], &count)
		if rc == deviceNotFound {
			continue
		}
		if rc != 0 {
			if reason == ErrNoGPU {
				reason = ErrUnavailable
			}
			continue
		}
		for _, id := range ids[:min(int(count), len(ids))] {
			d := &Device{api: a}
			if err := d.init(platform, id); err != nil {
				d.release()
				if err == ErrBuild || reason == ErrNoGPU {
					reason = err
				}
				continue
			}
			return d, nil
		}
	}
	return nil, reason
}

func (d *Device) init(platform, id uintptr) error {
	a := d.api
	var kind uint64
	var available, compiler uint32
	if id == 0 || a.info(id, deviceType, unsafe.Sizeof(kind), unsafe.Pointer(&kind), nil) != 0 ||
		kind&deviceGPU == 0 || kind&deviceCPU != 0 ||
		a.info(id, deviceAvailable, unsafe.Sizeof(available), unsafe.Pointer(&available), nil) != 0 || available == 0 {
		return ErrNoGPU
	}
	if a.info(id, deviceCompiler, unsafe.Sizeof(compiler), unsafe.Pointer(&compiler), nil) != 0 || compiler == 0 {
		return ErrBuild
	}
	var name [256]byte
	if a.info(id, deviceName, uintptr(len(name)), unsafe.Pointer(&name[0]), nil) == 0 {
		b, _, _ := bytes.Cut(name[:], []byte{0})
		d.name = strings.TrimSpace(strings.Map(func(r rune) rune {
			if unicode.IsPrint(r) {
				return r
			}
			return -1
		}, string(b)))
	}
	if d.name == "" {
		d.name = "OpenCL GPU"
	}
	var rc int32
	properties := [...]uintptr{contextPlatform, platform, 0}
	d.ctx = a.context(&properties[0], 1, &id, 0, 0, &rc)
	if rc != 0 || d.ctx == 0 {
		return ErrUnavailable
	}
	d.queue = a.queue(d.ctx, id, 0, &rc)
	if rc != 0 || d.queue == 0 {
		return ErrUnavailable
	}
	if err := d.compile(id); err != nil {
		return err
	}
	// Bounded, reusable device storage. No CL_MEM_USE_HOST_PTR buffers.
	for _, b := range []struct {
		handle *uintptr
		flags  uint64
		n      int
		arg    uint32
	}{
		{&d.weights, readOnly, weightCount(maxVocab) + heads, 0},
		{&d.ids, readOnly, maxWindow, 2},
		{&d.logits, writeOnly, maxVocab, 4},
	} {
		handle := a.buffer(d.ctx, b.flags, uintptr(b.n*4), 0, &rc)
		*b.handle = handle
		if rc != 0 || handle == 0 || a.setArg(d.kernel, b.arg, unsafe.Sizeof(handle), unsafe.Pointer(&handle)) != 0 {
			return ErrUnavailable
		}
	}
	return nil
}

func (d *Device) compile(id uintptr) error {
	// clCreateProgramWithSource takes a pointer to a pointer and copies
	// the bytes synchronously. Pin the referenced Go storage during the call.
	source := []byte(kernel.Source + "\x00")
	start, length := &source[0], uintptr(len(source)-1)
	var pin runtime.Pinner
	pin.Pin(start)
	defer pin.Unpin()
	var rc int32
	d.program = d.api.program(d.ctx, 1, &start, &length, &rc)
	if rc != 0 || d.program == 0 || d.api.build(d.program, 1, &id, "-cl-std=CL1.2", 0, 0) != 0 {
		return ErrBuild
	}
	d.kernel = d.api.kernel(d.program, "event_forward", &rc)
	var limit uintptr
	if rc != 0 || d.kernel == 0 || d.api.groupInfo(d.kernel, id, kernelGroupSize, unsafe.Sizeof(limit), &limit, nil) != 0 || limit < groupSize {
		return ErrBuild
	}
	return nil
}

func finite(data []float32) bool {
	for _, x := range data {
		if !(x >= -math.MaxFloat32 && x <= math.MaxFloat32) {
			return false
		}
	}
	return true
}

// Forward returns unnormalized logits. A nil weights slice reuses the most
// recent successful upload with the same vocabulary size. Both transfers
// block, and the in-order command queue completes the kernel before readback.
func (d *Device) Forward(weights []float32, vocab int, ids []int32) ([]float32, error) {
	if d == nil || d.api == nil {
		return nil, ErrUnavailable
	}
	if vocab < 2 || vocab > maxVocab || len(ids) == 0 || len(ids) > maxWindow ||
		(weights == nil && vocab != d.vocab) ||
		(weights != nil && ((len(weights) != weightCount(vocab) && len(weights) != weightCount(vocab)+heads) || !finite(weights))) {
		return nil, ErrInput
	}
	for _, id := range ids {
		if id < 0 || int(id) >= vocab {
			return nil, ErrInput
		}
	}
	a := d.api
	if weights != nil {
		d.vocab = 0
		// Explicitly clear any slopes left by a previous v2 model.
		if len(weights) == weightCount(vocab) {
			weights = append(weights[:len(weights):len(weights)], make([]float32, heads)...)
		}
		if a.write(d.queue, d.weights, blocking, 0, uintptr(len(weights)*4), unsafe.Pointer(&weights[0]), 0, 0, 0) != 0 {
			return nil, ErrExecution
		}
		d.vocab = vocab
	}
	v, count := int32(vocab), int32(len(ids))
	size := uintptr(groupSize)
	if a.write(d.queue, d.ids, blocking, 0, uintptr(len(ids)*4), unsafe.Pointer(&ids[0]), 0, 0, 0) != 0 ||
		a.setArg(d.kernel, 1, unsafe.Sizeof(v), unsafe.Pointer(&v)) != 0 ||
		a.setArg(d.kernel, 3, unsafe.Sizeof(count), unsafe.Pointer(&count)) != 0 ||
		a.run(d.queue, d.kernel, 1, nil, &size, &size, 0, 0, 0) != 0 {
		return nil, ErrExecution
	}
	out := make([]float32, vocab)
	if a.read(d.queue, d.logits, blocking, 0, uintptr(vocab*4), unsafe.Pointer(&out[0]), 0, 0, 0) != 0 || !finite(out) {
		return nil, ErrExecution
	}
	return out, nil
}

func (d *Device) release() {
	a := d.api
	if d.queue != 0 {
		a.finish(d.queue)
	}
	for _, buffer := range []uintptr{d.logits, d.ids, d.weights} {
		if buffer != 0 {
			a.releaseBuffer(buffer)
		}
	}
	if d.kernel != 0 {
		a.releaseKernel(d.kernel)
	}
	if d.program != 0 {
		a.releaseProgram(d.program)
	}
	if d.queue != 0 {
		a.releaseQueue(d.queue)
	}
	if d.ctx != 0 {
		a.releaseContext(d.ctx)
	}
}

func (d *Device) Close() {
	if d != nil && d.api != nil {
		d.release()
		d.api.unload()
		d.api = nil
	}
}
