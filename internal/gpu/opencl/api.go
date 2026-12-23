// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package opencl

import "unsafe"

// OpenCL 1.2 ABI. cl_int and cl_uint are always 32-bit, cl_bitfield is
// 64-bit, and opaque handles and size_t have native pointer width.
type api struct {
	platforms func(uint32, *uintptr, *uint32) int32
	devices   func(uintptr, uint64, uint32, *uintptr, *uint32) int32
	info      func(uintptr, uint32, uintptr, unsafe.Pointer, *uintptr) int32
	context   func(*uintptr, uint32, *uintptr, uintptr, uintptr, *int32) uintptr
	queue     func(uintptr, uintptr, uint64, *int32) uintptr
	program   func(uintptr, uint32, **byte, *uintptr, *int32) uintptr
	build     func(uintptr, uint32, *uintptr, string, uintptr, uintptr) int32
	kernel    func(uintptr, string, *int32) uintptr
	groupInfo func(uintptr, uintptr, uint32, uintptr, *uintptr, *uintptr) int32
	buffer    func(uintptr, uint64, uintptr, uintptr, *int32) uintptr
	setArg    func(uintptr, uint32, uintptr, unsafe.Pointer) int32
	write     func(uintptr, uintptr, uint32, uintptr, uintptr, unsafe.Pointer, uint32, uintptr, uintptr) int32
	run       func(uintptr, uintptr, uint32, *uintptr, *uintptr, *uintptr, uint32, uintptr, uintptr) int32
	read      func(uintptr, uintptr, uint32, uintptr, uintptr, unsafe.Pointer, uint32, uintptr, uintptr) int32
	finish    func(uintptr) int32

	releaseBuffer, releaseKernel, releaseProgram, releaseQueue, releaseContext func(uintptr) int32
	unload                                                                     func()
}

// Resolve before enumerating devices. A missing symbol must allow the
// parent process to fall back to CPU without calling a partially bound API.
func bind(symbol func(string) (uintptr, error), register func(any, uintptr), unload func()) (*api, error) {
	a := &api{unload: unload}
	for _, entry := range []struct {
		name string
		dst  any
	}{
		{"clGetPlatformIDs", &a.platforms},
		{"clGetDeviceIDs", &a.devices},
		{"clGetDeviceInfo", &a.info},
		{"clCreateContext", &a.context},
		{"clCreateCommandQueue", &a.queue},
		{"clCreateProgramWithSource", &a.program},
		{"clBuildProgram", &a.build},
		{"clCreateKernel", &a.kernel},
		{"clGetKernelWorkGroupInfo", &a.groupInfo},
		{"clCreateBuffer", &a.buffer},
		{"clSetKernelArg", &a.setArg},
		{"clEnqueueWriteBuffer", &a.write},
		{"clEnqueueNDRangeKernel", &a.run},
		{"clEnqueueReadBuffer", &a.read},
		{"clFinish", &a.finish},
		{"clReleaseMemObject", &a.releaseBuffer},
		{"clReleaseKernel", &a.releaseKernel},
		{"clReleaseProgram", &a.releaseProgram},
		{"clReleaseCommandQueue", &a.releaseQueue},
		{"clReleaseContext", &a.releaseContext},
	} {
		addr, err := symbol(entry.name)
		if err != nil || addr == 0 {
			unload()
			return nil, ErrUnavailable
		}
		register(entry.dst, addr)
	}
	return a, nil
}
