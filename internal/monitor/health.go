// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package monitor

import (
	"context"
	"crypto/sha256"
	"fmt"
	"slices"
	"strings"
	"time"

	"feuerwache.local/monitor/internal/flow"
	"feuerwache.local/monitor/internal/incidents"
	"feuerwache.local/monitor/internal/policy"
	"feuerwache.local/monitor/internal/provider"
	"feuerwache.local/monitor/internal/spectrum"
)

// SourceStatus handles outage and recovery edges from link.track, never raw
// heartbeats. Keep these operational events out of login and learning history.
func (m *Monitor) SourceStatus(ctx context.Context, host, source, status string, at time.Time) {
	h, ok := m.hosts.Host(host)
	if !ok || at.IsZero() || ctx.Err() != nil || !slices.Contains(h.Inputs(), source) {
		return
	}
	services := []string{source}
	switch source {
	case "native":
		services = h.Native()
	case "json":
		services = h.Applications
	}
	if !slices.ContainsFunc(services, func(service string) bool { return m.cfg.Enabled(host, service) }) {
		return
	}
	code := "source_unavailable"
	var reason string
	switch status {
	case "missing":
		reason = "Seit der Aktivierung ist keine Meldung eingegangen."
	case "offline":
		reason = "Seit mindestens 90 Sekunden fehlt der Kontakt."
	case "error":
		reason = "Der Sammler meldet einen Lesefehler."
	case "online":
		code = "source_recovered"
		reason = "Die Quelle ist nach einem Ausfall wieder erreichbar."
	default:
		return
	}
	m.recordHealth(ctx, h, source, status, code, reason, at, nil)
}

// ProviderStatus handles only published changes from the fixed catalog. A
// provider report alone never confirms a critical outage at a local site.
func (m *Monitor) ProviderStatus(ctx context.Context, change provider.Change) {
	if ctx.Err() != nil || change.At.IsZero() || change.Name == "" {
		return
	}
	status := change.Status
	var code, reason string
	switch status {
	case "degraded":
		code, reason = "provider_unavailable", "Der Anbieter meldet eine Einschränkung. Eigene Anbindung prüfen."
	case "outage":
		code, reason = "provider_unavailable", "Der Anbieter meldet einen Ausfall. Eigene Anbindung prüfen."
	case "escalated":
		code, reason = "provider_escalation", "Die Statusseite bestätigt eine anhaltende Störung. Eigene Anbindung prüfen."
	case "operational":
		status, code, reason = "online", "provider_recovered", "Der Anbieter meldet wieder Normalbetrieb."
	default:
		return
	}
	h := policy.Host{Name: "Anbieter · " + change.Name, Platform: "provider"}
	m.recordHealth(ctx, h, "provider", status, code, reason, change.At, change.Rules)
}

func (m *Monitor) recordHealth(ctx context.Context, h policy.Host, source, status, code, reason string, at time.Time, rules policy.Rules) {
	if config, ok := m.cfg.(interface{ Rules() policy.Rules }); ok && rules == nil {
		rules = config.Rules()
	}
	n := m.healthNotice(h, source, status, code, reason, at, rules)
	if m.archive != nil {
		if err := m.archive.Add(n.item, nil); err != nil {
			if seen, _ := m.archive.Exists(n.item.ID); seen {
				return
			}
			m.log.Error("Statuswechsel konnte nicht archiviert werden", "error", err)
		}
	}
	m.dispatchHealth(ctx, h, n)
}

type healthNotice struct {
	item    incidents.Event
	targets notificationTargets
}

func (m *Monitor) healthNotice(h policy.Host, source, status, code, reason string, at time.Time, rules policy.Rules) healthNotice {
	route := rules.Get(code).Route
	at = at.UTC()
	key := fmt.Sprintf("health\x00%s\x00%s\x00%s\x00%s", targetID(h), source, code, at.Format(time.RFC3339Nano))
	id := fmt.Sprintf("%x", sha256.Sum256([]byte(key)))[:24]
	targets, _ := m.targets()
	item := incidents.Event{ID: id, At: at, Host: h.Name, Service: source, Action: status, Result: status, Rule: code, Reason: reason, Route: route, Risk: "high"}
	if status == "online" {
		item.Risk = "low"
	} else if status == "escalated" {
		item.Risk = "critical"
	}
	item.Analysis = decision{}.analysis(item.Risk)
	deliveryState(&item, targets.alarm != nil, targets.messenger != nil)
	return healthNotice{item, targets}
}

func (m *Monitor) dispatchHealth(ctx context.Context, h policy.Host, n healthNotice) {
	item := n.item
	log := m.log.With("host", item.Host, "source", item.Service, "status", item.Action,
		"rule", item.Rule, "route", item.Route, "incident_id", item.ID, "risk", item.Risk)
	if item.Action == "online" {
		log.Info(item.Reason)
	} else {
		log.Warn(item.Reason)
	}
	if item.Route == "local" {
		return
	}
	subject := "Quelle " + item.Service
	switch {
	case strings.HasPrefix(item.Rule, "spectrum_"):
		subject = item.Service
	case strings.HasPrefix(item.Rule, "provider_"):
		subject = "öffentliche Statusseite"
	case strings.HasPrefix(item.Rule, "server_"):
		subject = "Serverkontakt"
	case strings.HasPrefix(item.Rule, "service_"), strings.HasPrefix(item.Rule, "web_"):
		subject = "Dienst " + strings.TrimPrefix(item.Service, "unit.")
	}
	a := flow.Alert{
		IncidentID: item.ID, Host: item.Host, Platform: h.Platform, Service: item.Service,
		Timestamp: item.At.Format(time.RFC3339), Action: item.Action, Reason: item.Rule,
		Message: fmt.Sprintf("Systemüberwachung auf %s, %s. %s Vorgang %s.", item.Host, subject, item.Reason, item.ID),
	}
	build := func(channel channels) flow.Alert {
		if channel == alarmChannels {
			return a.Button()
		}
		warning := a
		warning.Type = flow.WarningType
		return warning
	}
	if err := m.dispatch(ctx, n.targets, item.Route, item.Risk == "critical", build); err != nil {
		log.Error("Versand der Statusmeldung fehlgeschlagen", "error", err)
	}
}

// SpectrumStatus reuses the configured delivery channels, preview mode and
// per-channel receipts. A missing receiver cannot establish a radio outage.
func (m *Monitor) SpectrumStatus(ctx context.Context, c spectrum.Change) {
	if ctx.Err() != nil || c.At.IsZero() || !c.Band.Enabled {
		return
	}
	b := c.Band
	host := "Zentrale"
	if b.Node != spectrum.Central {
		host = strings.TrimPrefix(b.Node, "client:")
	}
	h := policy.Host{Name: host, Platform: "spectrum"}
	status, code := c.Stage, "spectrum_"+c.Stage
	switch c.Stage {
	case "warning", "missing":
	case "escalated":
		code = "spectrum_escalation"
	case "online":
		code = "spectrum_recovered"
	case "restored":
		status = "online"
	default:
		return
	}
	m.recordHealth(ctx, h, "Funk · "+b.Name+" ("+b.Port+")", status, code, c.Reason, c.At, nil)
}
