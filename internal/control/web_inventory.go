// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package control

import (
	"hash/maphash"
	"regexp"
	"slices"
	"strings"
	"time"

	"feuerwache.local/monitor/internal/services"
)

type webInventory struct {
	docker map[string]map[uint64]dockerHint
	// A broker process can predate both the first event and this connection.
	brokers map[string]time.Time
}

func (c *Control) invalidateWebInventory() {
	for host := range c.web.brokers {
		if !c.enabled(host, "docker") {
			delete(c.web.brokers, host)
		}
	}
	for host, hints := range c.web.docker {
		if !c.enabled(host, "docker") {
			for _, hint := range hints {
				hint.expiry.Stop()
			}
			delete(c.web.docker, host)
		}
	}
}

const dockerHintLifetime = 24 * time.Hour

var (
	webContainer = regexp.MustCompile(`^(?:[a-z0-9][a-z0-9_.-]*[-_])?(nginx|apache|apache2|httpd)[-_][1-9][0-9]*$`)
	hintSeed     = maphash.MakeSeed()
)

type dockerHint struct {
	service string
	at      time.Time
	running bool
	expiry  *time.Timer
}

// A sample only offers the MQTT reader. It cannot confirm readable broker
// logs or arm a systemd outage, and it expires independently of the event log.
func (c *Control) ReportSSHDockerMQTT(t Target, in SSHInput, running bool) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if in.Kind != "docker" || !in.Probe.IsZero() || !c.currentInput(t, in) {
		return false
	}
	return c.recordDockerMQTT(t.Name, running)
}

func (c *Control) ReportCollectorDockerMQTT(name string, der []byte) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.currentCollector(name, der) && c.recordDockerMQTT(name, true)
}

func (c *Control) recordDockerMQTT(host string, running bool) bool {
	if c.demo || c.hosts[host].Platform != "linux" || !c.enabled(host, "docker") {
		return false
	}
	if !running {
		delete(c.web.brokers, host)
		// Only a complete CLI inventory supplies negative evidence. Retire
		// older broker hints if a stop event was lost during disconnection.
		for key, hint := range c.web.docker[host] {
			if hint.service == "mqtt" && hint.running {
				hint.running = false
				c.web.docker[host][key] = hint
			}
		}
		return true
	}
	if c.web.brokers == nil {
		c.web.brokers = make(map[string]time.Time)
	}
	c.web.brokers[host] = time.Now().UTC()
	return true
}

// ObserveDocker consumes existing authorized lifecycle events. Keep only a
// process-local key to distinguish replicas, a category and the last edge.
func (c *Control) ObserveDocker(host, name, action string, at time.Time) {
	var running bool
	switch action {
	case "start", "restart", "unpause":
		running = true
	case "die", "stop", "destroy", "pause":
	default:
		return
	}
	now := time.Now()
	if now.Sub(at) >= dockerHintLifetime || at.Sub(now) > time.Minute {
		return
	}
	unit := strings.ToLower(name)
	if match := webContainer.FindStringSubmatch(unit); match != nil {
		unit = match[1]
	}
	var service string
	switch unit {
	case "nginx":
		service = "nginx"
	case "apache", "apache2", "httpd":
		service = "apache"
	default:
		if !services.DockerBrokerName(unit) {
			return
		}
		service = "mqtt"
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.demo || !c.enabled(host, "docker") {
		return
	}
	if service == "mqtt" && !running && !at.Before(c.web.brokers[host]) {
		// Invalidate the aggregate hint until the next sample. Individual
		// running replicas still have their own lifecycle observations.
		delete(c.web.brokers, host)
	}
	if c.web.docker == nil {
		c.web.docker = make(map[string]map[uint64]dockerHint)
	}
	hints := c.web.docker[host]
	if hints == nil {
		hints = make(map[uint64]dockerHint)
		c.web.docker[host] = hints
	}
	key := maphash.String(hintSeed, name)
	if prev, ok := hints[key]; ok {
		if at.Before(prev.at) {
			return
		}
		prev.expiry.Stop()
	} else if len(hints) >= 64 {
		return
	}
	// Discard the replica key even if no further events arrive. A delayed
	// callback must not remove a newer sample for the same replica.
	expiry := time.AfterFunc(time.Until(at.Add(dockerHintLifetime)), func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		current := c.web.docker[host]
		if current[key].at.Equal(at) {
			delete(current, key)
			if len(current) == 0 {
				delete(c.web.docker, host)
			}
		}
	})
	hints[key] = dockerHint{service, at.UTC(), running, expiry}
}

func (c *Control) dockerHints(host string, now time.Time) ([]string, time.Time) {
	var result []string
	var latest time.Time
	if at := c.web.brokers[host]; !at.IsZero() && now.Sub(at) < inventoryLifetime {
		result = append(result, "mqtt")
		latest = at
	}
	for _, h := range c.web.docker[host] {
		if !h.running || now.Sub(h.at) >= dockerHintLifetime {
			continue
		}
		if !slices.Contains(result, h.service) {
			result = append(result, h.service)
		}
		if h.at.After(latest) {
			latest = h.at
		}
	}
	slices.Sort(result)
	return result, latest
}
