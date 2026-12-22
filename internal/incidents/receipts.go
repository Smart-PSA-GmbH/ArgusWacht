// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package incidents

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"feuerwache.local/monitor/internal/flow"
)

// HTTP acceptance is durable in the existing receipt file before this update.
// On restart a rename that raced with shutdown is reconciled without a POST.
func (s *Store) Accepted(id string, messenger bool) error {
	column := "alarm"
	if messenger {
		column = "messenger"
	}
	_, err := s.db.Exec("UPDATE events SET "+column+"='accepted' WHERE id=? AND "+column+"!='accepted'", id)
	return err
}

var receiptName = regexp.MustCompile(`^(messenger-)?([0-9a-f]{24})\.(accepted|pending)\.json$`)

// Receipts also predating the archive are never submitted automatically.
// Keep unresolved receipts until reviewed, regardless of age.
func (s *Store) Receipts(dir string, now time.Time) error {
	if dir == "" {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	cutoff := now.Add(-time.Duration(s.retention.Receipts) * 24 * time.Hour)
	// Import incomplete deliveries first. Their other channel may already
	// have an acceptance receipt, regardless of the filename sort order.
	for _, accepted := range []bool{false, true} {
		for _, entry := range entries {
			if strings.HasSuffix(entry.Name(), ".accepted.json") != accepted {
				continue
			}
			parts := receiptName.FindStringSubmatch(entry.Name())
			if parts == nil || !entry.Type().IsRegular() {
				continue
			}
			info, err := entry.Info()
			if err != nil {
				if errors.Is(err, os.ErrNotExist) {
					continue
				}
				return err
			}
			path := filepath.Join(dir, entry.Name())
			id, msg := parts[2], parts[1] != ""
			if parts[3] == "accepted" {
				if err := s.Accepted(id, msg); err != nil {
					return err
				}
				if info.ModTime().Before(cutoff) {
					if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
						return err
					}
				}
				continue
			}
			// An old, incomplete receipt must still be visible to the operator.
			e := Event{ID: id, At: info.ModTime().UTC(), Host: "unbekannt", Service: "groupalarm", Action: "delivery", Result: "delivery", Risk: "high", Reason: "Importierter Versandbeleg. Vorgangs-ID bei Bedarf mit dem Flow-Verlauf abgleichen."}
			if info.Size() <= 64<<10 {
				var a flow.Alert
				if raw, err := os.ReadFile(path); err == nil && json.Unmarshal(raw, &a) == nil && a.IncidentID == id {
					e.Host, e.Service, e.Action, e.Rule = a.Host, a.Service, a.Action, a.Reason
					if stamp, err := time.Parse(time.RFC3339, a.Timestamp); err == nil {
						e.At = stamp.UTC()
					}
				}
			}
			if msg {
				e.Messenger = "pending"
				e.Route = "messenger"
			} else {
				e.Alarm = "pending"
				e.Route = "alarm"
				e.Risk = "critical"
			}
			exists, err := s.Exists(id)
			if err != nil {
				return err
			}
			if !exists {
				if err := s.Add(e, nil); err != nil {
					return err
				}
			} else {
				col := "alarm"
				if msg {
					col = "messenger"
				}
				if _, err := s.db.Exec("UPDATE events SET "+col+"='pending' WHERE id=? AND "+col+"=''", id); err != nil {
					return err
				}
			}
		}
	}
	return nil
}
