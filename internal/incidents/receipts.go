// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package incidents

import (
	"encoding/json"
	"errors"
	"math"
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

// MissingReceipts checks the reverse direction after file reconciliation.
// Read newest first so a busy collector cannot extend the scan. Release the
// single database connection before looking at files or reporting an issue.
func (s *Store) MissingReceipts(dir string, before time.Time, report func(id, channel string)) error {
	const batch = 128
	type pending struct {
		id               string
		alarm, messenger bool
	}
	cutoff := int64(math.MaxInt64)
	if !before.IsZero() {
		cutoff = before.UnixMilli()
	}
	beforeSeq := int64(math.MaxInt64)
	for {
		rows, err := s.db.Query(`SELECT seq,id,alarm='pending',messenger='pending' FROM events
 WHERE (alarm='pending' OR messenger='pending') AND seq<? AND received<?
 ORDER BY seq DESC LIMIT ?`, beforeSeq, cutoff, batch)
		if err != nil {
			return err
		}
		page := make([]pending, 0, batch)
		for rows.Next() {
			var p pending
			if err := rows.Scan(&beforeSeq, &p.id, &p.alarm, &p.messenger); err != nil {
				rows.Close()
				return err
			}
			page = append(page, p)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		for _, p := range page {
			if p.alarm && !hasReceipt(dir, p.id) {
				report(p.id, "Alarm")
			}
			if p.messenger && !hasReceipt(dir, "messenger-"+p.id) {
				report(p.id, "Messenger")
			}
		}
		if len(page) < batch {
			return nil
		}
	}
}

func hasReceipt(dir, stem string) bool {
	if dir == "" || !receiptName.MatchString(stem+".pending.json") {
		return false
	}
	// A receipt may be renamed from pending to accepted between checks.
	for _, suffix := range []string{".pending.json", ".accepted.json"} {
		if info, err := os.Lstat(filepath.Join(dir, stem+suffix)); err == nil && info.Mode().IsRegular() {
			return true
		}
	}
	return false
}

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
			if !info.Mode().IsRegular() {
				continue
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
