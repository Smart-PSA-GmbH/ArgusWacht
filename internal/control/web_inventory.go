// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package control

import (
	"hash/maphash"
	"regexp"
	"slices"
	"strings"
	"time"
)

type webInventory struct {
	docker map[string]map[uint64]dockerHint
}

func (c *Control) invalidateWebInventory() {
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
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.demo || !c.enabled(host, "docker") {
		return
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
