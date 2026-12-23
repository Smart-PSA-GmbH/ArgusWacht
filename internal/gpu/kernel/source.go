// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

// Package kernel embeds the OpenCL 1.2 forward pass for the event transformer.
package kernel

import _ "embed"

// Source exports event_forward. Dispatch one group of 32 work-items per
// history, with 1..16 token IDs in [0, vocab). The host normalizes the logits.
//
//go:embed event_forward.cl
var Source string
