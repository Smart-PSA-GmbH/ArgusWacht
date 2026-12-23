// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package main

import (
	_ "embed"
	"fmt"
	"io"
	"runtime"
	"strings"
)

//go:embed VERSION
var versionFile string

// Set at release time with -X main.revision=<commit>.
var revision = "local"

func printVersion(out io.Writer) {
	fmt.Fprintf(out, "ArgusWacht %s (%s/%s, %s)\n", strings.TrimSpace(versionFile), runtime.GOOS, runtime.GOARCH, revision)
}
