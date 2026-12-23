// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package incidents

import "feuerwache.local/monitor/internal/transformer"

// Analysis is a snapshot of the decision at ingestion. The archive must not
// reinterpret old events with the current configuration or model weights.
type Analysis struct {
	Combined    *JointVerdict `json:"combined,omitempty"`
	Score       int           `json:"score"`
	Factors     []Factor      `json:"factors"`
	Models      []ModelValue  `json:"models"`
	Sequence    []string      `json:"sequence"`
	Explanation string        `json:"explanation,omitempty"`
}

type Factor struct {
	Label  string `json:"label"`
	Points int    `json:"points"`
}

// Probability describes the observed next action, conditional on the
// preceding labels. Unknown predictions must not be interpreted as zero.
type ModelValue struct {
	ModelID     string                    `json:"model_id,omitempty"`
	Shadow      bool                      `json:"shadow,omitempty"`
	Threshold   float64                   `json:"threshold,omitempty"`
	Expected    []transformer.Alternative `json:"expected,omitempty"`
	Name        string                    `json:"name"`
	Known       bool                      `json:"known"`
	Probability float64                   `json:"probability"`
	Unusual     bool                      `json:"unusual"`
}

// JointVerdict records the model signal independently from rule severity,
// delivery settings and the operator's subsequent assessment.
type JointVerdict struct {
	Known   bool `json:"known"`
	Unusual bool `json:"unusual"`
}
