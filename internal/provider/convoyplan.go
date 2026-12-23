// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package provider

import "time"

const convoyPlan = "/api/status/public"

// ConvoyPlan caches its public summary. Require a recent provider timestamp
// even if an intermediary refreshes the HTTP Date header.
func parseConvoyPlan(data []byte) (report, error) {
	var s struct {
		CheckedAt  string `json:"checked_at"`
		Overall    string
		Components []struct{ Name, State string }
	}
	if decodeMonitorFeed(data, &s) != nil {
		return report{}, errFeed
	}
	at, err := time.Parse(time.RFC3339, s.CheckedAt)
	if err != nil || !fresh(at, time.Now()) {
		return report{}, errFeed
	}

	var r report
	switch s.Overall {
	case "operational":
		return report{status: "operational"}, nil
	case "degraded":
		r.status = "degraded"
	case "down":
		r.status = "outage"
	default: // "unknown" is inconclusive, including during a pending incident.
		return report{}, errFeed
	}
	for _, c := range s.Components {
		if c.State == "down" || c.State == "degraded" {
			r.add(c.Name)
		}
	}
	return r, nil
}
