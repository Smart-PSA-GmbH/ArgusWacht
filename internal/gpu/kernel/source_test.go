// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package kernel_test

import (
	"fmt"
	"os/exec"
	"strings"
	"testing"

	"feuerwache.local/monitor/internal/gpu/kernel"
	"feuerwache.local/monitor/internal/transformer"
)

func TestKernelShape(t *testing.T) {
	for name, size := range map[string]int{
		"WINDOW": transformer.Window, "WIDTH": transformer.Width,
		"HEADS": transformer.Heads, "HIDDEN": transformer.Hidden,
		"LANES": 32,
	} {
		if !strings.Contains(kernel.Source, fmt.Sprintf("#define %s %d\n", name, size)) {
			t.Errorf("OpenCL constant %s must be %d", name, size)
		}
	}
}

func TestOpenCL12Syntax(t *testing.T) {
	clang, err := exec.LookPath("clang")
	if err != nil {
		t.Skip("clang unavailable")
	}
	compile := func(src string) ([]byte, error) {
		cmd := exec.CommandContext(t.Context(), clang, "-x", "cl", "-cl-std=CL1.2", "-fsyntax-only", "-")
		cmd.Stdin = strings.NewReader(src)
		return cmd.CombinedOutput()
	}
	if out, err := compile("__kernel void probe(__global float *p) { p[get_local_id(0)] = exp(1.0f); }"); err != nil {
		t.Skipf("clang lacks OpenCL C support: %s", out)
	}
	if out, err := compile(kernel.Source); err != nil {
		t.Fatalf("OpenCL 1.2 compilation failed: %v\n%s", err, out)
	}
}
