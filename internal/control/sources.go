// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package control

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"time"

	"feuerwache.local/monitor/internal/event"
	"feuerwache.local/monitor/internal/policy"
)

// Only exact, known service names may offer additional log readers. No name
// reported by a host is ever used in a command or a file path.
func detectedSources(platform string, names []string) map[string]string {
	out := make(map[string]string)
	for _, name := range names {
		if code := detectedSource(platform, name); code != "" {
			out[name] = code
		}
	}
	return out
}

func detectedSource(platform, name string) string {
	unit := strings.ToLower(name)
	if platform == "linux" {
		unit = strings.TrimSuffix(unit, ".service")
		unit, _, _ = strings.Cut(unit, "@")
	}
	switch unit {
	case "ssh", "sshd":
		if platform == "linux" {
			return "ssh"
		}
	case "termservice":
		if platform == "windows" {
			return "rdp"
		}
	case "docker", "com.docker", "com.docker.service", "snap.docker.dockerd":
		return "docker"
	case "nginx":
		return "nginx"
	case "apache", "apache2", "apache2.4", "httpd":
		return "apache"
	case "mosquitto", "emqx", "vernemq":
		return "mqtt"
	case "fail2ban":
		if platform == "linux" {
			return "fail2ban"
		}
	case "ipban":
		if platform == "windows" {
			return "ipban"
		}
	case "keycloak":
		return "keycloak"
	case "kubelet", "kube-apiserver", "k3s", "k3s-agent":
		return "kubernetes"
	}
	return ""
}

// A collector must not replay web requests made while monitoring was off.
// Keep a start revision per active source, including static registrations.
func webStarts(next settings, hosts policy.Hosts) map[string]int {
	var starts map[string]int
	for name, h := range hosts {
		if next.Servers[name].Method == "ssh" {
			continue
		}
		for _, kind := range h.Inputs() {
			if !event.IsWeb(kind) || !inputOn(next, h, kind) {
				continue
			}
			key := name + "/" + kind
			start := next.WebStarts[key]
			if start < 1 || start > next.Revision {
				start = next.Revision
			}
			if starts == nil {
				starts = make(map[string]int)
			}
			starts[key] = start
		}
	}
	return starts
}

func (c *Control) WebStart(host, kind string) int {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if !event.IsWeb(kind) {
		return 0
	}
	if s := c.current.Servers[host]; s.Method == "ssh" {
		return s.SourceStarts[kind]
	}
	return c.current.WebStarts[host+"/"+kind]
}

func inputOn(cfg settings, s policy.Host, input string) bool {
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
			if kind == "native" || !inputOn(*next, s.Host, kind) {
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
		if s.Method != "ssh" || !slices.ContainsFunc(s.Inputs(), func(k string) bool { return inputOn(next, s.Host, k) }) {
			delete(c.sourceStatus, name)
			continue
		}
		old := c.current.Servers[name]
		for k := range statuses {
			if inputOn(next, s.Host, k) != inputOn(c.current, old.Host, k) {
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
	if c.demo || !c.enabled(s.Name, "") || kind == "" || kind == "native" || slices.Contains(s.Native(), kind) {
		return errors.New("Nur zusätzliche Dienstquellen im regulären Betrieb auswählen")
	}
	if s.Method == "ssh" && c.connections[s.Name].State != "online" {
		return errors.New("Für die Abfrage muss die SSH-Verbindung aktiv sein")
	}
	services := c.serviceView(s.Name)
	found := kind == "mqtt" && services != nil && slices.Contains(services.Docker, "mqtt")
	if services != nil && services.State == "ok" {
		for _, id := range detectedSources(s.Platform, services.Names) {
			if id == kind {
				found = true
				break
			}
		}
	}
	// Containerized web servers may only expose the two fixed log files.
	// Explicitly choosing one of these readers does not require a system unit.
	// Paired Linux clients enforce local Docker access independently.
	docker := kind == "docker" && s.Platform == "linux" && s.Method == "collector" && len(s.Certificate) > 0
	if !found && !docker && !event.IsWeb(kind) && !(change.Operation == "probe_source" && slices.Contains(s.Inputs(), kind)) {
		return errors.New("Der Dienst fehlt in der aktuellen Diensteliste. Abfrage abwarten.")
	}
	if change.Operation == "probe_source" {
		if s.Method != "ssh" || inputOn(c.current, s.Host, kind) || !c.inventoryActive(s.Name) {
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
		if inputOn(c.current, s.Host, kind) {
			out = append(out, SSHInput{Kind: kind, Start: s.SourceStarts[kind]})
		}
	}
	for kind, status := range c.sourceStatus[t.Name] {
		if status.State == "checking" && !inputOn(c.current, s.Host, kind) && time.Since(status.Time) < 90*time.Second {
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
		return !inputOn(c.current, s.Host, in.Kind) && status.State == "checking" && status.Time == in.Probe && time.Since(status.Time) < 90*time.Second
	}
	return inputOn(c.current, s.Host, in.Kind) && s.SourceStarts[in.Kind] == in.Start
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
