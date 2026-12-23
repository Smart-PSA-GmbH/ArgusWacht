// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package control

import (
	"errors"
	"maps"
	"regexp"
	"slices"

	"feuerwache.local/monitor/internal/policy"
	"feuerwache.local/monitor/internal/services"
)

var watchAlias = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}$`)

func validateWatches(watches map[string]map[string]string, hosts policy.Hosts) error {
	for name, units := range watches {
		h, exists := hosts[name]
		if !exists || len(units) > 64 {
			return errors.New("Für jeden bekannten Server lassen sich bis zu 64 zusätzliche Dienste überwachen")
		}
		seen := make(map[string]bool)
		for alias, unit := range units {
			key := unitKey(h.Platform, unit)
			if !watchAlias.MatchString(alias) || slices.Contains(h.Applications, "unit."+alias) {
				return errors.New("Ungültiger oder bereits vergebener Dienstalias")
			}
			if _, err := services.Normalize([]string{unit}); err != nil || seen[key] {
				return errors.New("Ungültiger oder bereits überwachter Systemdienst")
			}
			seen[key] = true
		}
	}
	return nil
}

func (s *settings) removeWatches(name string) {
	if _, ok := s.WatchedServices[name]; ok {
		s.WatchedServices = maps.Clone(s.WatchedServices)
		delete(s.WatchedServices, name)
	}
}

// A watch uses only the authenticated service list. It never grants log
// access or supplies a unit name to a shell. The caller holds c.mu.
func (c *Control) changeWatch(change ServerChange) error {
	name, alias, unit := change.Server.Name, change.WatchAlias, change.WatchUnit
	h, exists := c.hosts[name]
	if !exists || change.Source != "" || !watchAlias.MatchString(alias) {
		return errors.New("Server und Dienstalias prüfen. Bis zu 32 Kleinbuchstaben, Zahlen, - oder _, beginnend mit einem Buchstaben")
	}
	next := c.current
	next.Revision++
	units := maps.Clone(next.WatchedServices[name])
	adding := change.Operation == "watch_service"
	if adding {
		if c.demo {
			return errors.New("Systemdienste nur im regulären Betrieb zur Überwachung auswählen")
		}
		v := c.serviceView(name)
		if v == nil || v.State != "ok" || !slices.Contains(v.Names, unit) {
			return errors.New("Einen laufenden Dienst aus der aktuellen Diensteliste wählen")
		}
		if units[alias] != "" || next.AvailabilityStarts[name+"/"+detectedSource(h.Platform, unit)] != 0 {
			return errors.New("Dienst wird bereits überwacht oder der Alias ist vergeben")
		}
		if units == nil {
			units = make(map[string]string)
		}
		units[alias] = unit
	} else {
		if unit != "" || units[alias] == "" {
			return errors.New("Zum Entfernen nur einen vorhandenen Dienstalias angeben")
		}
		delete(units, alias)
	}
	next.WatchedServices = maps.Clone(next.WatchedServices)
	if next.WatchedServices == nil {
		next.WatchedServices = make(map[string]map[string]string)
	}
	if len(units) == 0 {
		delete(next.WatchedServices, name)
	} else {
		next.WatchedServices[name] = units
	}
	if err := c.apply(next, true); err != nil {
		return err
	}
	// The selected running unit is already a confirmed baseline. Preserve
	// the original sample time, even if the next report shows an outage.
	if v, ok := c.running[name]; ok {
		code := "unit." + alias
		if adding {
			if v.observations == nil {
				v.observations = make(map[string]policy.ServiceObservation)
			}
			v.observations[code] = policy.ServiceObservation{Start: c.current.AvailabilityStarts[name+"/"+code], At: v.Time, Running: true}
		} else {
			delete(v.observations, code)
		}
		c.running[name] = v
	}
	return nil
}
