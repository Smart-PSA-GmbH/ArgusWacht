// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package behavior

import (
	"net/netip"
	"strings"
	"time"

	"feuerwache.local/monitor/internal/event"
)

const (
	correlationWindow = 10 * time.Minute
	correlationLimit  = 8192
	failureThreshold  = 3
)

// Signals describes evidence for the current event only. Failures counts
// prior failed authentications by this principal from the same IP in the
// window. AfterFailures marks a login after at least three such failures.
// Escalation requires a subsequent privileged action in the same window.
//
// LateralSecrets requires the same principal to have successful activity
// on two other hosts before a Kubernetes Secrets read. SharedSource only
// links addresses and must never trigger an alarm by itself.
type Signals struct {
	Failures       int
	AfterFailures  bool
	Escalation     bool
	LateralSecrets bool
	SharedSource   bool
}

type correlationKey struct{ host, service, scope, id string }

type loginKey struct {
	principal string
	source    netip.Addr
}

type observation struct {
	correlationKey
	loginKey
	when, received time.Time
	order          uint64
	login, success bool
	signals        Signals
}

// Correlator keeps up to 8192 observations for ten minutes of arrival time.
// Event timestamps independently constrain each chain to ten minutes, so
// clock skew on one host cannot evict other hosts' history. The caller
// serializes Observe calls. The zero value is ready for use.
type Correlator struct {
	order  uint64
	recent []*observation
	byID   map[correlationKey]*observation
	logins map[loginKey]map[*observation]struct{}
}

func (c *Correlator) expire(now time.Time) {
	for len(c.recent) > 0 {
		old := c.recent[0]
		if len(c.recent) < correlationLimit && now.Sub(old.received) <= correlationWindow {
			return
		}
		c.recent[0] = nil
		c.recent = c.recent[1:]
		delete(c.byID, old.correlationKey)
		if old.login {
			group := c.logins[old.loginKey]
			delete(group, old)
			if len(group) == 0 {
				delete(c.logins, old.loginKey)
			}
		}
	}
}

// Observe requires the scoped principal returned by policy.Host.Principal
// or a trusted directory mapping. A raw username is not a principal. Replays
// of one scoped ID return its original findings for delivery retries.
func (c *Correlator) Observe(host, principal string, e event.Record, enabled func(string, string) bool) Signals {
	return c.ObserveAt(host, principal, e, enabled, time.Now())
}

// ObserveAt preserves the original receipt time when restoring a short window.
func (c *Correlator) ObserveAt(host, principal string, e event.Record, enabled func(string, string) bool, now time.Time) Signals {
	if host == "" || principal == "" || e.ID == "" || e.Time.IsZero() || strings.TrimSpace(e.User) == "" ||
		e.Observed || e.Service == "fail2ban" || e.Service == "ipban" || e.Service == "docker" ||
		e.Service == "kubernetes" && e.User == "system:anonymous" || enabled != nil && !enabled(host, e.Service) {
		return Signals{}
	}
	key := correlationKey{host, e.Service, e.Scope, e.ID}
	if prev := c.byID[key]; prev != nil && now.Sub(prev.received) <= correlationWindow {
		return prev.signals
	}
	c.expire(now)
	ip, _ := netip.ParseAddr(e.IP)
	ip = ip.Unmap()
	if ip.IsUnspecified() {
		ip = netip.Addr{}
	}
	c.order++
	current := &observation{
		correlationKey: key, when: e.Time, received: now, order: c.order,
		loginKey: loginKey{principal, ip}, login: IsLogin(e), success: e.Success,
	}
	eligible := func(prev *observation) bool {
		age := current.when.Sub(prev.when)
		return age >= 0 && age <= correlationWindow && (enabled == nil || enabled(prev.host, prev.service))
	}
	group := c.logins[current.loginKey]
	current.checkLogins(group, privilegeAssignment(e), eligible)
	if current.success && readsSecrets(e) {
		current.checkHosts(c.recent, eligible)
	}
	if c.byID == nil {
		c.byID = make(map[correlationKey]*observation)
		c.logins = make(map[loginKey]map[*observation]struct{})
	}
	if current.login {
		if group == nil {
			group = make(map[*observation]struct{})
			c.logins[current.loginKey] = group
		}
		group[current] = struct{}{}
	}
	c.recent = append(c.recent, current)
	c.byID[key] = current
	return current.signals
}

func (current *observation) checkLogins(group map[*observation]struct{}, assignment bool, eligible func(*observation) bool) {
	// Missing addresses only match other missing addresses. Arrival order
	// breaks ties when the source timestamps have only second precision.
	var lastLogin, resolved *observation
	for prev := range group {
		if !eligible(prev) {
			continue
		}
		if !prev.success {
			current.signals.Failures++
		} else {
			if lastLogin == nil || lastLogin.before(prev) {
				lastLogin = prev
			}
			if prev.signals.AfterFailures && (resolved == nil || resolved.before(prev)) {
				resolved = prev
			}
		}
	}
	if !current.success || current.signals.Failures < failureThreshold {
		return
	}
	current.signals.AfterFailures = current.login
	if current.login && resolved != nil {
		// Once a successful login has escalated a failure series, count
		// only fresh attempts for subsequent login warnings. Preserve the
		// original chain for a later privileged action.
		fresh := 0
		for prev := range group {
			if !prev.success && resolved.before(prev) && eligible(prev) {
				fresh++
			}
		}
		current.signals.AfterFailures = fresh >= failureThreshold
	}
	if lastLogin == nil || !assignment {
		return
	}
	// A login before the failures cannot complete this chain.
	count := 0
	for prev := range group {
		if !prev.success && prev.before(lastLogin) && eligible(prev) {
			count++
		}
	}
	current.signals.Escalation = count >= failureThreshold
}

func (current *observation) checkHosts(recent []*observation, eligible func(*observation) bool) {
	// Require two other hosts. Repeated reads on this API server
	// cannot turn a single earlier access into lateral movement.
	var firstPrincipalHost, firstSourceHost string
	for _, prev := range recent {
		sameSource := current.source.IsGlobalUnicast() && prev.source == current.source
		samePrincipal := prev.principal == current.principal
		if prev.host == current.host || !prev.success || !sameSource && !samePrincipal || !eligible(prev) {
			continue
		}
		if samePrincipal {
			if firstPrincipalHost != "" && firstPrincipalHost != prev.host {
				current.signals.LateralSecrets = true
				current.signals.SharedSource = false
				return
			}
			firstPrincipalHost = prev.host
		}
		if sameSource {
			if firstSourceHost != "" && firstSourceHost != prev.host {
				current.signals.SharedSource = true
			}
			firstSourceHost = prev.host
		}
	}
}

func (o *observation) before(other *observation) bool {
	return o.when.Before(other.when) || o.when.Equal(other.when) && o.order < other.order
}

// IsLogin excludes ordinary application errors and unconfirmed observations.
func IsLogin(e event.Record) bool {
	if e.Observed {
		return false
	}
	switch e.Action {
	case "login", "authenticate", "authn":
		return true
	case "connect":
		return e.Service == "mqtt"
	case "":
		return e.Service == "ssh" || e.Service == "interactive" || e.Service == "rdp" || e.Service == "network"
	}
	return false
}

func privilegeAssignment(e event.Record) bool {
	switch e.Action {
	case "role_assign", "role_grant", "grant_admin", "admin_grant", "privilege_grant", "privilege_escalation", "sudo":
		return true
	case "create":
		return e.Service == "kubernetes" && (resource(e.Scope) == "rolebindings" || resource(e.Scope) == "clusterrolebindings")
	}
	return false
}

func readsSecrets(e event.Record) bool {
	return e.Service == "kubernetes" && resource(e.Scope) == "secrets" &&
		(e.Action == "get" || e.Action == "list" || e.Action == "watch")
}

func resource(scope string) string {
	_, rest, _ := strings.Cut(scope, "/")
	name, _, _ := strings.Cut(rest, "/")
	return name
}
