// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package control

import (
	"slices"
	"strings"
	"time"

	"feuerwache.local/monitor/internal/policy"
)

// A revision survives rule changes and restarts. Removing a switch removes
// its revision too, even if it is turned back on between monitoring ticks.
func availabilityStarts(cfg settings, hosts policy.Hosts) map[string]int {
	starts := make(map[string]int)
	for name, h := range hosts {
		if _, off := slices.BinarySearch(cfg.Disabled, name); off {
			continue
		}
		activate := func(key string) {
			start := cfg.AvailabilityStarts[key]
			if start < 1 || start < h.Instance || start > cfg.Revision {
				start = cfg.Revision
			}
			starts[key] = start
		}
		inventory := inventoryEnabled(cfg, h)
		for _, code := range h.Services() {
			key := name + "/" + code
			if _, off := slices.BinarySearch(cfg.Disabled, key); off {
				continue
			}
			activate(name)
			if inventory && code != "network" && code != "interactive" && !slices.Contains(h.Applications, code) {
				activate(key)
			}
		}
		if !inventory {
			continue
		}
		for alias, unit := range cfg.WatchedServices[name] {
			if starts[name+"/"+detectedSource(h.Platform, unit)] == 0 {
				activate(name + "/unit." + alias)
			}
		}
	}
	return starts
}

func (c *Control) AvailabilityStart(name string) int {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if _, ok := c.hosts[name]; !ok {
		return 0
	}
	return c.current.AvailabilityStarts[name]
}

// Availability reports service codes and local aliases only. A stale,
// unsuccessful or pre-activation inventory cannot prove a service stopped.
func (c *Control) Availability() map[string]policy.Availability {
	c.mu.RLock()
	defer c.mu.RUnlock()
	now := time.Now()
	out := make(map[string]policy.Availability)
	for key, start := range c.current.AvailabilityStarts {
		name, code, service := strings.Cut(key, "/")
		v := out[name]
		if v.Start == 0 {
			v = policy.Availability{Instance: c.hosts[name].Instance, Start: c.current.AvailabilityStarts[name], Services: make(map[string]policy.ServiceObservation)}
		}
		if service {
			r := c.running[name]
			obs := r.observations[code]
			if r.State != "ok" || now.Sub(r.Time) > inventoryLifetime || obs.Start != start {
				obs = policy.ServiceObservation{Start: start}
			}
			v.Services[code] = obs
		}
		out[name] = v
	}
	return out
}

func unitKey(platform, unit string) string {
	if platform == "windows" {
		return strings.ToLower(unit)
	}
	return unit
}

// The caller holds c.mu and has verified the report's origin.
func (c *Control) observeServices(h policy.Host, names []string, now time.Time) map[string]policy.ServiceObservation {
	codes := make(map[string]bool)
	watches := c.current.WatchedServices[h.Name]
	units := make(map[string]bool)
	for _, name := range names {
		codes[detectedSource(h.Platform, name)] = true
		if len(watches) > 0 {
			units[unitKey(h.Platform, name)] = true
		}
	}
	out := make(map[string]policy.ServiceObservation)
	record := func(code string, running bool) {
		if start := c.current.AvailabilityStarts[h.Name+"/"+code]; start != 0 {
			out[code] = policy.ServiceObservation{Start: start, At: now, Running: running}
		}
	}
	for _, code := range h.Services() {
		record(code, codes[code])
	}
	for alias, unit := range watches {
		record("unit."+alias, units[unitKey(h.Platform, unit)])
	}
	return out
}
