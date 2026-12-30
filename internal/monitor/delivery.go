// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package monitor

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"feuerwache.local/monitor/internal/flow"
	"feuerwache.local/monitor/internal/policy"
)

// A preview must not suppress the first live delivery on the same channel.
// Bit positions are persisted in the short-lived restart context.
type channels uint8

const (
	liveAlarm channels = 1 << iota
	previewAlarm
	liveMessenger
	previewMessenger
	alarmChannels     = liveAlarm | previewAlarm
	messengerChannels = liveMessenger | previewMessenger
)

type deliveryPolicy struct {
	rules            policy.Rules
	alarm, messenger bool
	cooldown         time.Duration
}

func (p deliveryPolicy) selected(route string) channels {
	var selected channels
	if route == "alarm" || route == "both" {
		if p.alarm {
			selected |= liveAlarm
		} else {
			selected |= previewAlarm
		}
	}
	if route == "messenger" || route == "both" {
		if p.messenger {
			selected |= liveMessenger
		} else {
			selected |= previewMessenger
		}
	}
	return selected
}

// Preserve the dispatch keys stored in older restart records.
func (p deliveryPolicy) key(code string) string {
	key := p.rules.Get(code).Route
	selected := p.selected(key)
	if selected&liveAlarm != 0 {
		key += "/alarm"
	}
	if selected&liveMessenger != 0 {
		key += "/messenger"
	}
	return key
}

func (c channels) route() string {
	switch {
	case c&alarmChannels != 0 && c&messengerChannels != 0:
		return "both"
	case c&alarmChannels != 0:
		return "alarm"
	case c&messengerChannels != 0:
		return "messenger"
	default:
		return "local"
	}
}

// Reserve shared channels for the primary rule before applying its cooldown.
// A model hint must not reopen an already notified channel.
func (p deliveryPolicy) applyCooldown(d *decision, current *attempt, history []attempt, adaptive bool, key string) string {
	primary := p.selected(d.route)
	var model channels
	if d.code == "unusual_sequence" {
		model, primary = primary, 0
	} else if d.sequenceHint {
		model = p.selected(p.rules.Get("unusual_sequence").Route) &^ primary
	}
	requested := primary | model
	for _, a := range history {
		if a.user != current.user || a.clientID != current.clientID || a.ip != current.ip ||
			a.service != current.service || a.scope != current.scope || a.action != current.action {
			continue
		}
		age := current.when.Sub(a.when)
		if !adaptive && age >= 0 && age <= 10*time.Minute && a.result == policy.Failed {
			d.failures++
		}
		if age < 0 || age >= p.cooldown {
			continue
		}
		// A rejected attempt must never silence the following successful access.
		if d.code == "foreign_ip" && (a.result == policy.Failed) != (current.result == policy.Failed) {
			continue
		}
		model &^= a.modelChannels
		if a.dispatch == key && a.code == d.code {
			primary = 0
			if d.code == "unusual_sequence" && a.modelChannels == 0 {
				model = 0 // Restart context written before per-channel tracking.
			}
		}
	}
	if primary|model == 0 {
		d.repeated = requested != 0
		d.route = requested.route()
		return key
	}
	d.route = (primary | model).route()
	current.modelChannels = model
	if d.code != "unusual_sequence" {
		d.modelOnly = model
		if primary == 0 {
			return "" // A model-only delivery does not renew the primary cooldown.
		}
	}
	return key
}

type notificationTargets struct {
	alarm, messenger func(context.Context, flow.Alert) error
	mode             string
	revision         int
}

func (m *Monitor) targets() (notificationTargets, time.Duration) {
	alarm, messenger, cooldown, mode, revision := m.cfg.NotificationDelivery()
	return notificationTargets{alarm, messenger, mode, revision}, cooldown
}

// A rule can request two GroupAlarm flows. They share one local notification,
// even if both HTTP calls fail or the first message is acknowledged immediately.
func (m *Monitor) dispatch(ctx context.Context, targets notificationTargets, route string, critical bool, build func(channels) flow.Alert) error {
	local := m.Local
	enqueue := func(a flow.Alert) {
		if local == nil || targets.mode == "groupalarm" {
			return
		}
		status, err := local.Enqueue(a.IncidentID, a.Host, a.Service, a.Reason, critical)
		local = nil
		switch {
		case err != nil:
			m.log.Error("Lokale Benachrichtigung fehlgeschlagen", "incident_id", a.IncidentID, "error", err)
		case status == "queued":
			m.log.Info("Für App bereitgestellt", "host", a.Host, "service", a.Service, "incident_id", a.IncidentID)
		case status == "no_devices":
			m.log.Warn("Keine App gekoppelt", "incident_id", a.IncidentID)
		}
		if status != "" && m.archive != nil {
			if err := m.archive.SetLocalAlarm(a.IncidentID, status); err != nil {
				m.log.Error("Status der App-Benachrichtigung konnte nicht gespeichert werden", "incident_id", a.IncidentID, "error", err)
			}
		}
	}
	notify := func(channel channels, send func(context.Context, flow.Alert) error) error {
		a := build(channel)
		if targets.mode == "app" || targets.mode == "both" {
			enqueue(a)
		}
		if send == nil || targets.mode == "app" {
			preview := "GroupAlarm-Vorschau ohne Versand"
			if channel == messengerChannels {
				preview = "GroupAlarm-Messenger-Vorschau ohne Versand"
			}
			m.log.Info(preview, "host", a.Host, "service", a.Service, "payload", a.Payload())
			enqueue(a)
			return nil
		}
		failed, err := m.deliver(ctx, a, send, route == "both")
		if failed {
			enqueue(a)
		}
		return err
	}
	var err error
	if route == "alarm" || route == "both" {
		err = notify(alarmChannels, targets.alarm)
	}
	if route == "messenger" || route == "both" {
		err = errors.Join(err, notify(messengerChannels, targets.messenger))
	}
	return err
}

// Write the exact outbound JSON before attempting the POST. Keep uncertain
// results for manual reconciliation. An HTTP timeout can still mean delivery.
func (m *Monitor) deliver(ctx context.Context, a flow.Alert, send func(context.Context, flow.Alert) error, both bool) (failed bool, deliveryErr error) {
	key, channel := a.IncidentID, "Alarm"
	if a.Type == flow.WarningType {
		channel = "Messenger"
	}
	log := m.log.With("channel", channel, "host", a.Host, "service", a.Service)
	defer func() {
		if deliveryErr != nil {
			log.Error("GroupAlarm-Versand vor HTTP-Aufruf abgebrochen. Belege und Flow-Verlauf manuell prüfen.", "incident_id", a.IncidentID, "error", deliveryErr)
		}
	}()
	if m.dir == "" {
		return true, errors.New("Verzeichnis für Versandbelege fehlt")
	}
	if a.Type == flow.WarningType {
		// A replay after restart can lack the context of a previous critical
		// chain. Never downgrade a pending or accepted alarm to a second POST.
		if !both {
			for _, suffix := range []string{".pending.json", ".accepted.json"} {
				if _, err := os.Stat(filepath.Join(m.dir, key+suffix)); err == nil {
					return false, nil
				} else if !errors.Is(err, os.ErrNotExist) {
					return true, err
				}
			}
		}
		key = "messenger-" + key
	}
	base := filepath.Join(m.dir, key)
	pending, accepted := base+".pending.json", base+".accepted.json"
	if info, err := os.Lstat(accepted); err == nil {
		if !info.Mode().IsRegular() {
			return true, errors.New("Annahmebeleg ist keine reguläre Datei")
		}
		m.markAccepted(a)
		return false, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return true, err
	}
	f, err := os.OpenFile(pending, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if errors.Is(err, os.ErrExist) {
		log.Warn("Versandstatus offen, kein erneuter Aufruf. Flow-Verlauf manuell prüfen.", "incident_id", a.IncidentID)
		return false, nil
	}
	if err != nil {
		return true, err
	}
	if err = json.NewEncoder(f).Encode(a.Payload()); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err = errors.Join(err, closeErr); err != nil {
		_ = os.Remove(pending)
		return true, err
	}
	if err := send(ctx, a); err != nil {
		log.Error("GroupAlarm-Versand manuell prüfen", "incident_id", a.IncidentID, "error", err)
		m.forget(a.Host, a.IncidentID)
		return true, nil
	}
	if err := os.Rename(pending, accepted); err != nil {
		log.Error("HTTP angenommen, Statusdatei prüfen", "incident_id", a.IncidentID, "error", err)
	} else {
		m.markAccepted(a)
		log.Info("GroupAlarm HTTP angenommen", "incident_id", a.IncidentID)
	}
	return false, nil
}

func (m *Monitor) markAccepted(a flow.Alert) {
	if m.archive != nil {
		if err := m.archive.Accepted(a.IncidentID, a.Type == flow.WarningType); err != nil {
			m.log.Error("HTTP-Annahme nur im Versandbeleg gespeichert", "incident_id", a.IncidentID)
		}
	}
}
