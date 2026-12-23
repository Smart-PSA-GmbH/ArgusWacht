// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package control

import (
	"bytes"
	"slices"
	"time"

	"feuerwache.local/monitor/internal/policy"
)

// RunningServices is kept in memory only. Names describe what was running at
// LastSuccess, independent of which access logs are actually being read.
type RunningServices struct {
	observations map[string]policy.ServiceObservation
	State        string     `json:"state"`
	Time         time.Time  `json:"time"`
	LastSuccess  *time.Time `json:"last_success,omitempty"`
	Names        []string   `json:"names,omitempty"`
	Docker       []string   `json:"docker,omitempty"`
	Message      string     `json:"message,omitempty"`
}

const inventoryLifetime = 150 * time.Second

// The caller holds c.mu for the following checks and snapshots.
func (c *Control) inventoryActive(name string) bool {
	h, ok := c.hosts[name]
	return ok && inventoryEnabled(c.current, h)
}

func inventoryEnabled(cfg settings, h policy.Host) bool {
	_, off := slices.BinarySearch(cfg.Disabled, h.Name)
	services := h.Native()
	if cfg.Servers[h.Name].Method == "ssh" {
		services = h.Services()
	}
	return !off && slices.Contains(h.Inputs(), "native") && slices.ContainsFunc(services, func(service string) bool {
		_, disabled := slices.BinarySearch(cfg.Disabled, h.Name+"/"+service)
		return !disabled
	})
}

func (c *Control) serviceView(name string) *RunningServices {
	docker, at := c.dockerHints(name, time.Now())
	v, ok := c.running[name]
	if !ok || !c.inventoryActive(name) {
		if len(docker) == 0 {
			return nil
		}
		return &RunningServices{State: "docker", Time: at, Docker: docker,
			Message: "Hinweise aus Docker-Ereignissen. Keine aktuelle Liste der Systemdienste."}
	}
	if !c.demo && v.State == "ok" && time.Since(v.Time) > inventoryLifetime {
		v.State = "stale"
		v.Message = "Keine aktuelle Diensteliste empfangen."
	}
	v.Names = slices.Clone(v.Names)
	v.observations = nil
	v.Docker = docker
	return &v
}

func (c *Control) reportServices(name string, names []string, failed bool, authorized func() bool) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.demo || !authorized() || !c.inventoryActive(name) {
		return false
	}
	now := time.Now().UTC()
	v := c.running[name]
	v.Time = now
	if failed {
		v.observations = nil
		v.State = "error"
		v.Message = "Dienstabfrage fehlgeschlagen. Dienstverwaltung und Leserechte prüfen."
	} else {
		v.State, v.Message = "ok", ""
		v.Names = slices.Clone(names)
		v.LastSuccess = &now
		v.observations = c.observeServices(c.hosts[name], names, now)
	}
	c.running[name] = v
	return true
}

// Only the currently registered worker may publish a result for a target.
func (c *Control) ReportSSHServices(t Target, names []string, failed bool) bool {
	return c.reportServices(t.Name, names, failed, func() bool {
		s := c.current.Servers[t.Name]
		return s.Method == "ssh" && s.Generation == t.Generation && s.LoginRevision == t.LoginRevision && s.Fingerprint == t.Fingerprint && s.Account == t.Account
	})
}

// Recheck authorization after reading the request body in case the client
// certificate was replaced while a report was in flight.
func (c *Control) ReportCollectorServices(name string, der []byte, names []string, failed bool) bool {
	return c.reportServices(name, names, failed, func() bool {
		if len(der) == 0 {
			return false
		}
		if s, managed := c.current.Servers[name]; managed {
			return s.Method == "collector" && bytes.Equal(s.Certificate, der)
		}
		_, ok := c.base[name]
		return ok
	})
}
