// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package provider

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"
	"time"
)

// Numeric keys identify Uptime Kuma monitors. Check every object before
// encoding/json merges duplicate keys or silently replaces a status.
func decodeMonitorFeed(data []byte, dst any) error {
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	if !uniqueKeys(d, 0) || json.Unmarshal(data, dst) != nil {
		return errFeed
	}
	return nil
}

func uniqueKeys(d *json.Decoder, depth int) bool {
	if depth > 32 {
		return false
	}
	tok, err := d.Token()
	if err != nil {
		return false
	}
	if tok != json.Delim('{') && tok != json.Delim('[') {
		return true
	}
	keys := map[string]bool{}
	for d.More() {
		if tok == json.Delim('{') {
			k, err := d.Token()
			name, ok := k.(string)
			name = strings.ToLower(name)
			if err != nil || !ok || keys[name] {
				return false
			}
			keys[name] = true
		}
		if !uniqueKeys(d, depth+1) {
			return false
		}
	}
	_, err = d.Token()
	return err == nil
}

// UptimeRobot publishes current monitor states plus 90 days of history.
// An old downtime or a paused monitor cannot establish a current failure.
func fireplanReport(data []byte) (report, error) {
	var s struct {
		Status string
		Data   []struct {
			MonitorID         int
			Name, StatusClass string
		}
		Statistics struct {
			Counts struct{ Total, Up, Down, Paused *int }
		}
	}
	if decodeMonitorFeed(data, &s) != nil || s.Status != "ok" || len(s.Data) == 0 {
		return report{}, errFeed
	}
	c := s.Statistics.Counts
	if c.Total == nil || *c.Total != len(s.Data) || c.Up == nil || c.Down == nil || c.Paused == nil {
		return report{}, errFeed
	}
	var r report
	seen := map[int]bool{}
	up, down, paused := 0, 0, 0
	for _, m := range s.Data {
		if m.MonitorID <= 0 || seen[m.MonitorID] || !(strings.HasPrefix(m.Name, "fireplan.") || strings.HasPrefix(m.Name, "fireplan ")) {
			return report{}, errFeed
		}
		seen[m.MonitorID] = true
		switch m.StatusClass {
		case "success":
			up++
		case "danger":
			down++
			r.add(m.Name)
		case "black":
			paused++
		default:
			return report{}, errFeed
		}
	}
	if *c.Up != up || *c.Down != down || *c.Paused != paused {
		return report{}, errFeed
	}
	switch {
	case down == len(s.Data):
		r.status = "outage"
	case down > 0:
		r.status = "degraded"
	case paused > 0:
		return report{}, errFeed
	default:
		r.status = "operational"
	}
	return r, nil
}

// AlarmPunkt publishes metadata and rolling heartbeat histories separately.
// Only the latest UTC observation for every listed monitor is authoritative.
func alarmPunktReport(page, beats []byte, now time.Time) (report, error) {
	var s struct {
		Config          struct{ Slug string }
		PublicGroupList []struct {
			MonitorList []struct {
				ID   int
				Name string
			}
		}
		MaintenanceList []json.RawMessage
	}
	var h struct {
		HeartbeatList map[string][]struct {
			Time   string
			Status *int
		}
	}
	if decodeMonitorFeed(page, &s) != nil || s.Config.Slug != "alarmpunkt" || s.MaintenanceList == nil ||
		decodeMonitorFeed(beats, &h) != nil || len(h.HeartbeatList) == 0 {
		return report{}, errFeed
	}
	var r report
	total := len(h.HeartbeatList)
	maintenance := len(s.MaintenanceList) > 0
	down := 0
	for _, group := range s.PublicGroupList {
		for _, m := range group.MonitorList {
			id := strconv.Itoa(m.ID)
			history := h.HeartbeatList[id]
			if m.ID <= 0 || m.Name == "" || len(history) == 0 {
				return report{}, errFeed
			}
			delete(h.HeartbeatList, id)
			latest := history[len(history)-1]
			at, err := time.Parse(time.DateTime, latest.Time)
			if err != nil || !fresh(at, now) || latest.Status == nil {
				return report{}, errFeed
			}
			switch *latest.Status {
			case 0:
				down++
				r.add(m.Name)
			case 1:
			case 3:
				maintenance = true
				r.add(m.Name)
			default: // pending or unsupported
				return report{}, errFeed
			}
		}
	}
	if len(h.HeartbeatList) != 0 {
		return report{}, errFeed
	}
	switch {
	case maintenance:
		r.status = "maintenance"
	case down == total:
		r.status = "outage"
	case down > 0:
		r.status = "degraded"
	default:
		r.status = "operational"
	}
	return r, nil
}
