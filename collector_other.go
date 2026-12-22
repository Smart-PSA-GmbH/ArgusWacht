// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

//go:build !windows

package main

import (
	"context"
	"errors"
	"io"
)

var errWindowsService = errors.New("-windows-service ist nur unter Windows verfügbar")

func runWindowsCollector(collectorGroup) error {
	return errWindowsService
}

func runInstalledWindows(string, func(context.Context, io.Writer, func()) error) error {
	return errWindowsService
}
