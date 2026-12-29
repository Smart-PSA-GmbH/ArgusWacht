// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package provider

import (
	"slices"
	"time"
)

const floriaXFeed = "/api/summary"

// FloriaX combines automatic probes and editorial updates. Only current
// component states count. Historical incidents may already be resolved.
func floriaXReport(data []byte, now time.Time) (report, error) {
	var summary struct {
		GeneratedAt time.Time
		Status      string
		Components  []struct {
			ID, Name, Status, Measured string
			Automatic                  bool
			CheckedAt                  time.Time
		}
	}
	if decodeMonitorFeed(data, &summary) != nil || !fresh(summary.GeneratedAt, now) {
		return report{}, errFeed
	}
	levels := []string{"unreported", "operational", "unknown", "maintenance", "degraded", "partial", "major"}
	var r report
	switch summary.Status {
	case "operational", "maintenance":
		r.status = summary.Status
	case "degraded", "partial":
		r.status = "degraded"
	case "major":
		r.status = "outage"
	default:
		return report{}, errFeed
	}

	automatic := make(map[string]bool)
	worst := 0
	for _, c := range summary.Components {
		level := slices.Index(levels, c.Status)
		if _, seen := automatic[c.ID]; c.ID == "" || seen || level < 0 {
			return report{}, errFeed
		}
		automatic[c.ID] = c.Automatic
		if c.Automatic {
			// A manual alert can override an unknown probe. An automatic
			// result alone expires three minutes after measurement.
			measured := slices.Index(levels, c.Measured)
			if measured <= 0 || measured > level ||
				(c.Measured != "unknown" && (!fresh(c.CheckedAt, now) ||
					c.CheckedAt.After(summary.GeneratedAt) || summary.GeneratedAt.Sub(c.CheckedAt) > 3*time.Minute)) {
				return report{}, errFeed
			}
		}
		worst = max(worst, level)
		switch c.Status {
		case "major", "partial", "degraded":
			r.add(c.Name)
		case "maintenance":
			if r.status == "maintenance" {
				r.add(c.Name)
			}
		}
	}
	// The provider does not publish an origin field. Check the service
	// identities and the declared aggregate before accepting a recovery.
	for _, id := range []string{"web", "api", "mqtt", "groupalarm"} {
		if !automatic[id] {
			return report{}, errFeed
		}
	}
	for _, id := range []string{"alarm", "push", "database", "ios", "android"} {
		if _, present := automatic[id]; !present {
			return report{}, errFeed
		}
	}
	if levels[worst] != summary.Status {
		return report{}, errFeed
	}
	return r, nil
}
