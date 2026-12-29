// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

//go:build !cpuonly && windows && amd64

package meshstick

import (
	"context"

	"github.com/ebitengine/purego"
	"golang.org/x/sys/windows"
)

type windowsBackend interface {
	devices() ([]string, error)
	scan(context.Context, string, []int64, bool, func() []int, func([]float64) error) error
}

func load() (windowsBackend, error) {
	lib, err := windows.LoadLibraryEx("libusb-1.0.dll", 0, windows.LOAD_LIBRARY_SEARCH_SYSTEM32)
	if err == nil {
		api, err := bind(func(name string) (uintptr, error) { return windows.GetProcAddress(lib, name) }, purego.RegisterFunc)
		if err == nil {
			return api, nil
		}
		_ = windows.FreeLibrary(lib)
	}
	return loadWinUSB()
}
