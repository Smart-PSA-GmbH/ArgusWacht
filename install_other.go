// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

//go:build !windows

package main

import "os"

func makeInstallDir(path string) error {
	return os.Mkdir(path, 0700)
}

func isAdministrator() bool { return os.Geteuid() == 0 }
