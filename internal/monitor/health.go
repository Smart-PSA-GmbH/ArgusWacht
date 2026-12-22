// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package monitor

import (
	"context"
	"crypto/sha256"
	"fmt"
	"slices"
	"time"

	"feuerwache.local/monitor/internal/flow"
	"feuerwache.local/monitor/internal/policy"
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
	var rules policy.Rules
	if config, ok := m.cfg.(interface{ Rules() policy.Rules }); ok {
		rules = config.Rules()
	}
	route := rules.Get(code).Route
	at = at.UTC()
	key := fmt.Sprintf("health\x00%s\x00%s\x00%s\x00%s", targetID(h), source, code, at.Format(time.RFC3339Nano))
	id := fmt.Sprintf("%x", sha256.Sum256([]byte(key)))[:24]
	log := m.log.With("host", host, "source", source, "status", status, "rule", code, "route", route, "incident_id", id)
	send, _ := m.cfg.Delivery()
	messenger := m.cfg.Messenger()
	if err := m.recordHealth(host, source, status, id, code, route, at, send != nil, messenger != nil); err != nil {
		log.Error("Statuswechsel konnte nicht archiviert werden", "error", err)
	}
	if status == "online" {
		log.Info(reason)
	} else {
		log.Warn(reason)
	}
	if route == "local" {
		return
	}
	a := flow.Alert{
		IncidentID: id, Host: host, Platform: h.Platform, Service: source,
		Timestamp: at.Format(time.RFC3339), Action: status, Reason: code,
		Message: fmt.Sprintf("Systemüberwachung auf %s, Quelle %s. %s Vorgang %s.", host, source, reason, id),
	}
	notify := func(channel string, alert flow.Alert, send func(context.Context, flow.Alert) error) {
		if send == nil {
			log.Info("GroupAlarm-Vorschau ohne Versand", "channel", channel, "payload", alert.Payload())
			return
		}
		if m.dir == "" {
			log.Error("Verzeichnis für Versandbelege fehlt", "channel", channel)
			return
		}
		if err := m.deliver(ctx, alert, send, route == "both"); err != nil {
			log.Error("Versand der Statusmeldung fehlgeschlagen", "channel", channel, "error", err)
		}
	}
	if route == "alarm" || route == "both" {
		notify("Alarm", a.Button(), send)
	}
	if route == "messenger" || route == "both" {
		a.Type = flow.WarningType
		notify("Messenger", a, messenger)
	}
}
