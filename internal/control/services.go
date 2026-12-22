// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package control

import (
	"bytes"
	"slices"
	"time"
)

// RunningServices is kept in memory only. Names describe what was running at
// LastSuccess, independent of which access logs are actually being read.
type RunningServices struct {
	State       string     `json:"state"`
	Time        time.Time  `json:"time"`
	LastSuccess *time.Time `json:"last_success,omitempty"`
	Names       []string   `json:"names,omitempty"`
	Message     string     `json:"message,omitempty"`
}

// The caller holds c.mu for the following checks and snapshots.
func (c *Control) inventoryActive(name string) bool {
	h, ok := c.hosts[name]
	_, off := slices.BinarySearch(c.current.Disabled, name)
	services := h.Native()
	if c.current.Servers[name].Method == "ssh" {
		services = h.Services()
	}
	return ok && !off && slices.Contains(h.Inputs(), "native") && slices.ContainsFunc(services, func(service string) bool {
		_, disabled := slices.BinarySearch(c.current.Disabled, name+"/"+service)
		return !disabled
	})
}

func (c *Control) serviceView(name string) *RunningServices {
	if !c.inventoryActive(name) {
		return nil
	}
	v, ok := c.running[name]
	if !ok {
		return nil
	}
	if !c.demo && v.State == "ok" && time.Since(v.Time) > 150*time.Second {
		v.State = "stale"
		v.Message = "Keine aktuelle Diensteliste empfangen."
	}
	v.Names = slices.Clone(v.Names)
	return &v
}

func (c *Control) reportServices(name string, names []string, failed bool) bool {
	if c.demo || !c.inventoryActive(name) {
		return false
	}
	now := time.Now().UTC()
	v := c.running[name]
	v.Time = now
	if failed {
		v.State = "error"
		v.Message = "Dienstabfrage fehlgeschlagen. Dienstverwaltung und Leserechte prüfen."
	} else {
		v.State, v.Message = "ok", ""
		v.Names = slices.Clone(names)
		v.LastSuccess = &now
	}
	c.running[name] = v
	return true
}

// Only the currently registered worker may publish a result for a target.
func (c *Control) ReportSSHServices(t Target, names []string, failed bool) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := c.current.Servers[t.Name]
	if s.Method != "ssh" || s.Generation != t.Generation || s.LoginRevision != t.LoginRevision || s.Fingerprint != t.Fingerprint || s.Account != t.Account {
		return false
	}
	return c.reportServices(t.Name, names, failed)
}

// Recheck authorization after reading the request body in case the client
// certificate was replaced while a report was in flight.
func (c *Control) ReportCollectorServices(name string, der []byte, names []string, failed bool) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(der) == 0 {
		return false
	}
	if s, managed := c.current.Servers[name]; managed {
		if s.Method != "collector" || !bytes.Equal(s.Certificate, der) {
			return false
		}
	} else if _, ok := c.base[name]; !ok {
		return false
	}
	return c.reportServices(name, names, failed)
}
