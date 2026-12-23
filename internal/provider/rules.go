// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package provider

import (
	"errors"
	"maps"
	"math"

	"feuerwache.local/monitor/internal/policy"
)

// Rules describes an explicit per-page choice. An absent entry inherits
// the central policy, including future edits to its delivery routes.
type Rules struct {
	Warning    string `json:"warning"`
	Alarm      string `json:"alarm"`
	Minutes    int    `json:"minutes"`
	Recovery   string `json:"recovery"`
	OutageOnly bool   `json:"outage_only"`
}

func (r Rules) policy() policy.Rules {
	return policy.Rules{
		"provider_unavailable": {Route: r.Warning},
		"provider_escalation":  {Route: r.Alarm, Threshold: r.Minutes},
		"provider_recovered":   {Route: r.Recovery},
	}
}

func (r Rules) validate(p Provider) error {
	if r.OutageOnly && !p.SupportsOutageOnly {
		return errors.New("Diese Statusseite unterscheidet keine Ausfallstufen")
	}
	_, err := policy.Rules(nil).With(r.policy())
	return err
}

// SetRules also works before monitoring starts. Saving a rule neither
// enables a source nor replays a notice for an ongoing incident.
func (m *Monitor) SetRules(revision int, id string, rules *Rules) (View, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	item := m.items[id]
	switch {
	case m.demo:
		return View{}, errors.New("Anbieter in der Demo nur zur Ansicht")
	case item == nil:
		return View{}, errors.New("Unbekannter Anbieter")
	case revision != m.cfg.Revision:
		return View{}, ErrConflict
	case revision >= math.MaxInt-1:
		return View{}, errSettings
	}
	before, custom := m.cfg.Rules[id]
	if rules == nil && !custom || rules != nil && custom && *rules == before {
		return m.view(), nil
	}
	next := m.cfg
	next.Revision++
	next.Rules = maps.Clone(m.cfg.Rules)
	if rules == nil {
		delete(next.Rules, id)
	} else {
		if err := rules.validate(item.view); err != nil {
			return View{}, err
		}
		if next.Rules == nil {
			next.Rules = make(map[string]Rules)
		}
		next.Rules[id] = *rules
	}
	// A partial disruption observed before switching to outage-only
	// must never count towards a later full-outage confirmation.
	if marker := next.Enabled[id]; marker.State == "pending" && rules != nil && rules.OutageOnly && !before.OutageOnly {
		next.Enabled = maps.Clone(m.cfg.Enabled)
		if item.view.Status == "degraded" {
			next.Enabled[id] = incident{State: "clear"}
		} else {
			next.Enabled[id] = incident{State: "pending"}
		}
	}
	if err := m.commit(next); err != nil {
		return View{}, err
	}
	return m.view(), nil
}
