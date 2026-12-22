// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package control

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"time"
)

// Only exact, known service names may offer additional log readers. No name
// reported by a host is ever used in a command or a file path.
func detectedSources(platform string, names []string) map[string]string {
	out := make(map[string]string)
	for _, name := range names {
		unit := strings.ToLower(name)
		if platform == "linux" {
			unit = strings.TrimSuffix(unit, ".service")
			unit, _, _ = strings.Cut(unit, "@")
		}
		switch unit {
		case "ssh", "sshd":
			if platform == "linux" {
				out[name] = "ssh"
			}
		case "termservice":
			if platform == "windows" {
				out[name] = "rdp"
			}
		case "docker", "com.docker", "com.docker.service", "snap.docker.dockerd":
			out[name] = "docker"
		case "mosquitto", "emqx", "vernemq":
			out[name] = "mqtt"
		case "fail2ban":
			if platform == "linux" {
				out[name] = "fail2ban"
			}
		case "ipban":
			if platform == "windows" {
				out[name] = "ipban"
			}
		case "keycloak":
			out[name] = "keycloak"
		case "kubelet", "kube-apiserver", "k3s", "k3s-agent":
			out[name] = "kubernetes"
		}
	}
	return out
}

func inputOn(cfg settings, s managed, input string) bool {
	if _, off := slices.BinarySearch(cfg.Disabled, s.Name); off || !slices.Contains(s.Inputs(), input) {
		return false
	}
	if input == "native" {
		return slices.ContainsFunc(s.Native(), func(service string) bool {
			_, off := slices.BinarySearch(cfg.Disabled, s.Name+"/"+service)
			return !off
		})
	}
	_, off := slices.BinarySearch(cfg.Disabled, s.Name+"/"+input)
	return !off
}

// A new activation starts optional sources at the current end. Preserve the
// checkpoint across a reconnect or restart while the source remains enabled.
func (c *Control) updateStarts(next *settings) {
	next.Servers = maps.Clone(next.Servers)
	for name, s := range next.Servers {
		if s.Method != "ssh" {
			continue
		}
		s.SourceStarts = nil
		for _, kind := range s.Inputs() {
			if kind == "native" || !inputOn(*next, s, kind) {
				continue
			}
			if s.SourceStarts == nil {
				s.SourceStarts = make(map[string]int)
			}
			start := c.current.Servers[name].SourceStarts[kind]
			if start == 0 {
				start = next.Revision
			}
			s.SourceStarts[kind] = start
		}
		next.Servers[name] = s
	}
}

func (c *Control) invalidateSources(next settings) {
	for name, statuses := range c.sourceStatus {
		s := next.Servers[name]
		if s.Method != "ssh" || !slices.ContainsFunc(s.Inputs(), func(k string) bool { return inputOn(next, s, k) }) {
			delete(c.sourceStatus, name)
			continue
		}
		old := c.current.Servers[name]
		for k := range statuses {
			if inputOn(next, s, k) != inputOn(c.current, old, k) {
				delete(statuses, k)
			}
		}
	}
}

func (c *Control) sourceView(name string) map[string]Connection {
	v := maps.Clone(c.sourceStatus[name])
	for kind, status := range v {
		if status.State != "error" && time.Since(status.Time) > 90*time.Second {
			status.State, status.Message = "stale", "Keine aktuelle Bestätigung für diese Quelle."
			v[kind] = status
		}
	}
	return v
}

// changeSource runs under c.mu. Only use the saved registration and the
// latest authenticated inventory. Client-supplied target fields are ignored.
func (c *Control) changeSource(change ServerChange, s managed) error {
	kind := change.Source
	if c.demo || kind == "" || kind == "native" || slices.Contains(s.Native(), kind) {
		return errors.New("Nur zusätzliche Dienstquellen im regulären Betrieb auswählen")
	}
	if s.Method == "ssh" && c.connections[s.Name].State != "online" {
		return errors.New("Für die Abfrage muss die SSH-Verbindung aktiv sein")
	}
	found := false
	if services := c.serviceView(s.Name); services != nil && services.State == "ok" {
		for _, id := range detectedSources(s.Platform, services.Names) {
			if id == kind {
				found = true
				break
			}
		}
	}
	if !found && !(change.Operation == "probe_source" && slices.Contains(s.Inputs(), kind)) {
		return errors.New("Der Dienst fehlt in der aktuellen Diensteliste. Abfrage abwarten.")
	}
	if change.Operation == "probe_source" {
		if s.Method != "ssh" || inputOn(c.current, s, kind) || !c.inventoryActive(s.Name) {
			return errors.New("Leserechte separat nur für ausgeschaltete Zusatzquellen eines verbundenen SSH-Servers prüfen")
		}
		if c.sourceView(s.Name)[kind].State == "checking" {
			return errors.New("Leserechte werden bereits geprüft")
		}
		c.setSourceStatus(s.Name, kind, "checking", "Leserechte werden geprüft …")
		return nil
	}
	if slices.Contains(s.Inputs(), kind) {
		return errors.New("Quelle bereits eingerichtet. Den vorhandenen Schalter verwenden.")
	}
	next := c.current
	next.Revision++
	next.Servers = maps.Clone(next.Servers)
	s.Collectors = append(slices.Clone(s.Inputs()), kind)
	next.Servers[s.Name] = s
	return c.apply(next, true)
}

func (c *Control) setSourceStatus(name, kind, state, message string) {
	if c.sourceStatus[name] == nil {
		c.sourceStatus[name] = make(map[string]Connection)
	}
	c.sourceStatus[name][kind] = Connection{State: state, Message: message, Time: time.Now().UTC()}
}

// SSHInput binds an asynchronous read to the activation or one-off probe
// that requested it, including when a switch is toggled during a read.
type SSHInput struct {
	Kind  string
	Start int
	Probe time.Time
}

func (c *Control) currentSSH(t Target) bool {
	s := c.current.Servers[t.Name]
	return s.Method == "ssh" && s.Generation == t.Generation && s.LoginRevision == t.LoginRevision &&
		s.Account == t.Account && s.Fingerprint == t.Fingerprint && c.inventoryActive(t.Name)
}

func (c *Control) SSHInputs(t Target) []SSHInput {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if !c.currentSSH(t) {
		return nil
	}
	s := c.current.Servers[t.Name]
	var out []SSHInput
	for _, kind := range s.Inputs() {
		if inputOn(c.current, s, kind) {
			out = append(out, SSHInput{Kind: kind, Start: s.SourceStarts[kind]})
		}
	}
	for kind, status := range c.sourceStatus[t.Name] {
		if status.State == "checking" && !inputOn(c.current, s, kind) && time.Since(status.Time) < 90*time.Second {
			out = append(out, SSHInput{Kind: kind, Probe: status.Time})
		}
	}
	return out
}

func (c *Control) currentInput(t Target, in SSHInput) bool {
	if !c.currentSSH(t) {
		return false
	}
	s := c.current.Servers[t.Name]
	if !in.Probe.IsZero() {
		status := c.sourceStatus[t.Name][in.Kind]
		return !inputOn(c.current, s, in.Kind) && status.State == "checking" && status.Time == in.Probe && time.Since(status.Time) < 90*time.Second
	}
	return inputOn(c.current, s, in.Kind) && s.SourceStarts[in.Kind] == in.Start
}

func (c *Control) Reading(t Target, in SSHInput) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return in.Probe.IsZero() && c.currentInput(t, in)
}

func (c *Control) ReportInput(t Target, in SSHInput, state, message string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.currentInput(t, in) {
		return false
	}
	c.setSourceStatus(t.Name, in.Kind, state, message)
	return true
}
