// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package monitor

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"feuerwache.local/monitor/internal/flow"
)

// Write the exact outbound JSON before attempting the POST. Keep uncertain
// results for manual reconciliation. An HTTP timeout can still mean delivery.
func (m *Monitor) deliver(ctx context.Context, a flow.Alert, send func(context.Context, flow.Alert) error, both, critical bool) error {
	key, channel := a.IncidentID, "Alarm"
	if a.Type == flow.WarningType {
		// A replay after restart can lack the context of a previous critical
		// chain. Never downgrade a pending or accepted alarm to a second POST.
		if !both {
			for _, suffix := range []string{".pending.json", ".accepted.json"} {
				if _, err := os.Stat(filepath.Join(m.dir, key+suffix)); err == nil {
					return nil
				} else if !errors.Is(err, os.ErrNotExist) {
					return err
				}
			}
		}
		key, channel = "messenger-"+key, "Messenger"
	}
	log := m.log.With("channel", channel, "host", a.Host, "service", a.Service)
	base := filepath.Join(m.dir, key)
	pending, accepted := base+".pending.json", base+".accepted.json"
	if _, err := os.Stat(accepted); err == nil {
		m.markAccepted(a)
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	f, err := os.OpenFile(pending, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if errors.Is(err, os.ErrExist) {
		log.Warn("Versandstatus offen, kein erneuter Aufruf", "incident_id", a.IncidentID)
		return nil
	}
	if err != nil {
		return err
	}
	if err = json.NewEncoder(f).Encode(a.Payload()); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err = errors.Join(err, closeErr); err != nil {
		_ = os.Remove(pending)
		return err
	}
	if err := send(ctx, a); err != nil {
		if critical && a.Type != flow.WarningType && m.Fallback != nil {
			var rejected flow.Rejected
			if fallbackErr := m.Fallback.Failed(a.IncidentID, a.Host, a.Service, a.Reason, errors.As(err, &rejected)); fallbackErr != nil {
				log.Error("Lokaler Ersatzversand fehlgeschlagen", "incident_id", a.IncidentID, "error", fallbackErr)
			}
		}
		log.Error("GroupAlarm-Versand manuell prüfen", "incident_id", a.IncidentID, "error", err)
		m.forget(a.Host, a.IncidentID)
		return nil
	}
	if err := os.Rename(pending, accepted); err != nil {
		log.Error("HTTP angenommen, Statusdatei prüfen", "incident_id", a.IncidentID, "error", err)
	} else {
		m.markAccepted(a)
		log.Info("GroupAlarm HTTP angenommen", "incident_id", a.IncidentID)
	}
	return nil
}

func (m *Monitor) markAccepted(a flow.Alert) {
	if m.archive != nil {
		if err := m.archive.Accepted(a.IncidentID, a.Type == flow.WarningType); err != nil {
			m.log.Error("HTTP-Annahme nur im Versandbeleg gespeichert", "incident_id", a.IncidentID)
		}
	}
}
