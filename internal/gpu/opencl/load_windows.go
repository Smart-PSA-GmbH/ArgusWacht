// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

//go:build !cpuonly && windows && amd64

package opencl

import (
	"github.com/ebitengine/purego"
	"golang.org/x/sys/windows"
)

// Supported reports build support. Open checks the actual driver and GPU.
const Supported = true

func load() (*api, error) {
	lib, err := windows.LoadLibraryEx("OpenCL.dll", 0, windows.LOAD_LIBRARY_SEARCH_SYSTEM32)
	if err != nil {
		return nil, ErrUnavailable
	}
	return bind(func(s string) (uintptr, error) {
		return windows.GetProcAddress(lib, s)
	}, purego.RegisterFunc, func() { _ = windows.FreeLibrary(lib) })
}
