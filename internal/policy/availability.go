// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package policy

import "time"

// Start identifies one continuous activation, independent of rule edits.
type Availability struct {
	Instance, Start int
	Services        map[string]ServiceObservation
}

// At is zero when no fresh, successful inventory is available. The absence
// of evidence cannot establish an outage or a recovery.
type ServiceObservation struct {
	Start   int
	At      time.Time
	Running bool
}

// Outage exposes the current stage to the administration console. Delivery
// receipts remain authoritative for whether an HTTP endpoint accepted it.
type Outage struct {
	Host      string     `json:"host"`
	Service   string     `json:"service"`
	Since     time.Time  `json:"since"`
	Warned    bool       `json:"warned"`
	Escalated bool       `json:"escalated"`
	Next      *time.Time `json:"next,omitempty"`
}
