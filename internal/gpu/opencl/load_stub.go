// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

//go:build cpuonly || !((((linux && !android) || (darwin && !ios)) && (amd64 || arm64)) || (windows && amd64))

package opencl

// Supported is false on CPU-only builds, including unsupported platforms.
const Supported = false

func load() (*api, error) {
	return nil, ErrUnavailable
}
