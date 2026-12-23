// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

//go:build !cpuonly && ((linux && !android) || (darwin && !ios)) && (amd64 || arm64)

package opencl

import (
	"runtime"

	"github.com/ebitengine/purego"
)

// Supported reports build support. Open checks the actual driver and GPU.
const Supported = true

func load() (*api, error) {
	path := "libOpenCL.so.1"
	if runtime.GOOS == "darwin" {
		path = "/System/Library/Frameworks/OpenCL.framework/OpenCL"
	}
	lib, err := purego.Dlopen(path, purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return nil, ErrUnavailable
	}
	return bind(func(s string) (uintptr, error) {
		return purego.Dlsym(lib, s)
	}, purego.RegisterFunc, func() { _ = purego.Dlclose(lib) })
}
