// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

//go:build cpuonly || !((((linux && !android) || (darwin && !ios)) && (amd64 || arm64)) || (windows && amd64))

package meshstick

func load() (*usbAPI, error) {
	return nil, failure{Unsupported, "Dieser Build unterstützt keine USB-Meshsticks."}
}
