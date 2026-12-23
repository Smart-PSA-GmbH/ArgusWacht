// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package monitor

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	"feuerwache.local/monitor/internal/event"
	"feuerwache.local/monitor/internal/incidents"
	"feuerwache.local/monitor/internal/policy"
)

type availabilityConfig interface {
	Availability() map[string]policy.Availability
	AvailabilityStart(string) int
	Rules() policy.Rules
}

type availabilityKey = incidents.AvailabilityKey
type availabilityState = incidents.AvailabilityState

type contact struct {
	instance, start int
	at              time.Time
	confirmed       bool
}

// Outages has one worker. Neither a slow HTTP flow nor SQLite holds the
// contacts lock, so the receiver can continue processing real heartbeats.
type Outages struct {
	monitor  *Monitor
	cfg      availabilityConfig
	states   map[availabilityKey]availabilityState
	mu       sync.Mutex
	contacts map[string]contact
	view     []policy.Outage
}

func (m *Monitor) NewOutages(cfg availabilityConfig) (*Outages, error) {
	states := make(map[availabilityKey]availabilityState)
	if m.archive != nil {
		var err error
		states, err = m.archive.Availability()
		if err != nil {
			return nil, err
		}
	}
	return &Outages{monitor: m, cfg: cfg, states: states, contacts: make(map[string]contact)}, nil
}

func (o *Outages) Contact(host string, instance int, at time.Time) {
	start := o.cfg.AvailabilityStart(host)
	if start == 0 || at.IsZero() {
		return
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	prev := o.contacts[host]
	if prev.confirmed && prev.start == start && (prev.instance > instance || prev.at.After(at)) {
		return
	}
	o.contacts[host] = contact{instance, start, at.UTC(), true}
}

func (o *Outages) lastContact(host string, current policy.Availability, now time.Time) contact {
	o.mu.Lock()
	defer o.mu.Unlock()
	last := o.contacts[host]
	if last.instance != current.Instance || last.start != current.Start {
		last = contact{current.Instance, current.Start, now, false}
		o.contacts[host] = last
	}
	return last
}

func (o *Outages) View() []policy.Outage {
	o.mu.Lock()
	defer o.mu.Unlock()
	return slices.Clone(o.view)
}

func (o *Outages) Run(ctx context.Context) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for ctx.Err() == nil {
		o.check(ctx, time.Now().UTC())
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func category(service string) string {
	switch {
	case service == "":
		return "server"
	case event.IsWeb(service):
		return "web"
	default:
		return "service"
	}
}

func deadline(key availabilityKey, state availabilityState, rules policy.Rules) time.Time {
	group := category(key.Service)
	if state.Warned.IsZero() {
		return state.Since.Add(time.Duration(rules.Get(group+"_unavailable").Threshold) * time.Second)
	}
	return state.Warned.Add(time.Duration(rules.Get(group+"_escalation").Threshold) * time.Minute)
}

func (o *Outages) check(ctx context.Context, now time.Time) {
	current := o.cfg.Availability()
	rules := o.cfg.Rules()
	o.mu.Lock()
	maps.DeleteFunc(o.contacts, func(name string, _ contact) bool { _, ok := current[name]; return !ok })
	o.mu.Unlock()
	for k, old := range o.states {
		host := current[k.Host]
		start := host.Start
		if k.Service != "" {
			start = host.Services[k.Service].Start
		}
		if start == 0 || start != old.Start || host.Instance != old.Instance {
			o.save(ctx, k, availabilityState{}, "", now, rules)
		}
	}
	for name, h := range current {
		if ctx.Err() != nil {
			return
		}
		k := availabilityKey{Host: name}
		last := o.lastContact(name, h, now)
		timeout := time.Duration(rules.Get("server_unavailable").Threshold) * time.Second
		old := o.states[k]
		timedOut := now.Sub(last.at) >= timeout
		if old.Start != 0 {
			// A longer grace period must never count as a recovery. On restart
			// give the server time to check in before escalating a saved outage.
			if last.confirmed && last.at.After(old.Since) {
				o.save(ctx, k, availabilityState{}, "online", now, rules)
			} else if (last.confirmed || timedOut) && !old.Escalated && !now.Before(deadline(k, old, rules)) {
				old.Escalated = true
				o.save(ctx, k, old, "escalated", now, rules)
			}
			if o.states[k].Start != 0 || timedOut {
				continue
			}
		} else if timedOut {
			o.save(ctx, k, availabilityState{Start: h.Start, Instance: h.Instance, Since: last.at, Warned: now}, "offline", now, rules)
			continue
		}
		if !last.confirmed {
			continue
		}
		for service, sample := range h.Services {
			if sample.Start == 0 || sample.At.IsZero() || sample.At.After(now) {
				continue
			}
			o.observe(ctx, availabilityKey{Host: name, Service: service}, h.Instance, sample, now, rules)
		}
	}
	o.publish(rules)
}

// The first valid running observation arms a service. Missing or failed
// inventories can't establish a stop. A delayed alarm needs a successful
// inventory at or after the deadline, even when a server was unreachable.
func (o *Outages) observe(ctx context.Context, k availabilityKey, instance int, s policy.ServiceObservation, now time.Time, rules policy.Rules) {
	old := o.states[k]
	if old.Start != 0 && (old.Start != s.Start || old.Instance != instance) {
		return
	}
	if s.Running {
		if old.Start == 0 || !old.Since.IsZero() {
			status := ""
			if !old.Warned.IsZero() {
				status = "online"
			}
			o.save(ctx, k, availabilityState{Instance: instance, Start: s.Start}, status, now, rules)
		}
		return
	}
	if old.Start == 0 || old.Escalated {
		return
	}
	next := old
	if next.Since.IsZero() {
		next.Since = s.At.UTC()
	}
	status := ""
	due := deadline(k, next, rules)
	if next.Warned.IsZero() && !now.Before(due) {
		next.Warned = now
		status = "offline"
	} else if !next.Warned.IsZero() && !s.At.Before(due) {
		next.Escalated = true
		status = "escalated"
	}
	if next != old {
		o.save(ctx, k, next, status, now, rules)
	}
}

// Earlier deliveries in this pass may have waited for an HTTP response.
// Recheck before committing a notification about a potentially changed host.
func (o *Outages) stillCurrent(k availabilityKey, next availabilityState, status string, now time.Time, rules policy.Rules) bool {
	h := o.cfg.Availability()[k.Host]
	if status == "online" {
		next = o.states[k]
	}
	if h.Start == 0 || h.Instance != next.Instance || !maps.Equal(rules, o.cfg.Rules()) {
		return false
	}
	if k.Service == "" {
		if h.Start != next.Start {
			return false
		}
		last := o.lastContact(k.Host, h, now)
		return (last.confirmed && last.at.After(next.Since)) == (status == "online")
	}
	s := h.Services[k.Service]
	return s.Start == next.Start && !s.At.IsZero() && !s.At.After(now) && s.Running == (status == "online")
}

func (o *Outages) save(ctx context.Context, k availabilityKey, next availabilityState, status string, now time.Time, rules policy.Rules) {
	m := o.monitor
	var n healthNotice
	var item *incidents.Event
	h, ok := m.hosts.Host(k.Host)
	if ctx.Err() != nil {
		return
	}
	if status != "" {
		if !ok || !o.stillCurrent(k, next, status, now, rules) {
			return
		}
		group := category(k.Service)
		code := group + "_unavailable"
		source := k.Service
		if source == "" {
			source = "server"
		}
		switch status {
		case "escalated":
			code = group + "_escalation"
		case "online":
			code = group + "_recovered"
		}
		reason := policy.RuleTitle(code) + "."
		if status == "escalated" {
			reason = fmt.Sprintf("%s. Erste Meldung am %s.", policy.RuleTitle(code), next.Warned.Local().Format("02.01.2006 um 15:04:05 MST"))
		}
		n = m.healthNotice(h, source, status, code, reason, now, rules)
		item = &n.item
	}
	if m.archive != nil {
		if err := m.archive.SaveAvailability(k, next, item); err != nil {
			m.log.Error("Verfügbarkeitsstatus konnte nicht gespeichert werden", "host", k.Host, "source", k.Service, "error", err)
			return
		}
	}
	if next.Start == 0 {
		delete(o.states, k)
	} else {
		o.states[k] = next
	}
	if item != nil {
		m.dispatchHealth(ctx, h, n)
	}
}

func (o *Outages) publish(rules policy.Rules) {
	var list []policy.Outage
	for k, s := range o.states {
		if s.Since.IsZero() {
			continue
		}
		entry := policy.Outage{Host: k.Host, Service: k.Service, Since: s.Since, Warned: !s.Warned.IsZero(), Escalated: s.Escalated}
		if !s.Escalated {
			at := deadline(k, s, rules)
			entry.Next = &at
		}
		list = append(list, entry)
	}
	slices.SortFunc(list, func(a, b policy.Outage) int {
		return cmp.Or(cmp.Compare(a.Host, b.Host), cmp.Compare(a.Service, b.Service))
	})
	o.mu.Lock()
	o.view = list
	o.mu.Unlock()
}
