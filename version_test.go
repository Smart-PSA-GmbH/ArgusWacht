// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"fmt"
	"runtime"
	"strings"
	"testing"
)

func TestVersionCommands(t *testing.T) {
	want := fmt.Sprintf("ArgusWacht %s (%s/%s, %s)\n", strings.TrimSpace(versionFile), runtime.GOOS, runtime.GOARCH, revision)
	for _, arg := range []string{"version", "--version"} {
		var out strings.Builder
		if err := run(context.Background(), []string{arg}, &out); err != nil || out.String() != want {
			t.Errorf("%s returned %q, %v", arg, out.String(), err)
		}
	}
}
