// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package monitor

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"feuerwache.local/monitor/internal/behavior"
	"feuerwache.local/monitor/internal/event"
	"feuerwache.local/monitor/internal/incidents"
	"feuerwache.local/monitor/internal/policy"
)

// Only the restart context contains collector and identity metadata. It
// expires separately from the administrator's bounded event history.
type resumeEvent struct {
	Host               string
	Instance           int
	Event              event.Record
	Result             policy.Result
	Code, Dispatch     string
	ModelChannels      channels `json:",omitempty"`
	Principal, Mapping string
	Model              bool
}

func correlationTarget(h policy.Host) string {
	// Invalidate only correlation when identity mappings change. Login counters
	// and learning profiles continue to belong to the same host generation.
	if len(h.Identities) == 0 && len(h.Allow) == 0 {
		return targetID(h)
	}
	raw, _ := json.Marshal([]any{h.Identities, h.Allow})
	return fmt.Sprintf("%s@%x", targetID(h), sha256.Sum256(raw))
}

func (m *Monitor) correlationActive(target, service string) bool {
	name, _, _ := strings.Cut(target, "@")
	h, ok := m.hosts.Host(name)
	return ok && correlationTarget(h) == target && m.cfg.Enabled(name, service)
}

// A chain may contain thousands of observations from the same few sources.
// Check each mapping once per evaluation and never cache across live updates.
func (m *Monitor) correlationChecks() func(string, string) bool {
	checked := make(map[origin]bool)
	return func(target, service string) bool {
		key := origin{target, service}
		if enabled, ok := checked[key]; ok {
			return enabled
		}
		enabled := m.correlationActive(target, service)
		checked[key] = enabled
		return enabled
	}
}

// Attach runs before any ingress starts. It does not re-evaluate past rules,
// modify learned profiles or send notifications.
func (m *Monitor) Attach(s *incidents.Store) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s == nil || m.archive != nil {
		return errors.New("Ereignisdatenbank nicht verfügbar oder bereits verbunden")
	}
	m.archive = s
	m.WarnMissingReceipts(time.Time{})
	return m.restore()
}

// WarnMissingReceipts checks every open channel before ingress. During service leave enough time
// for the sender to prepare the receipt for each channel of a new event.
func (m *Monitor) WarnMissingReceipts(before time.Time) {
	if m.archive == nil {
		return
	}
	if err := m.archive.MissingReceipts(m.dir, before, func(id, channel string) {
		m.log.Warn("GroupAlarm-Versandbeleg fehlt oder ist nicht prüfbar. Flow-Verlauf manuell prüfen.", "incident_id", id, "channel", channel)
	}); err != nil {
		m.log.Error("Offene Versandbelege konnten nicht geprüft werden", "error", err)
	}
}

func (m *Monitor) restore() error {
	m.history = make(map[string][]attempt)
	m.blocks = make(map[banKey]time.Time)
	m.paths = make(map[string]trail)
	m.correlator = behavior.Correlator{}
	now := time.Now()
	active := m.correlationChecks()
	return m.archive.Restore(now, func(id string, received time.Time, raw []byte) error {
		var item resumeEvent
		if json.Unmarshal(raw, &item) != nil || item.Event.Time.IsZero() || item.Host == "" || (item.Event.HasSSHMetadata() && !item.Event.ValidSSH()) {
			return errors.New("Ungültiges Ereignis im Wiederanlauf der Zentrale")
		}
		h, ok := m.hosts.Host(item.Host)
		e := item.Event
		if !ok || h.Instance != item.Instance || !m.cfg.Enabled(h.Name, e.Service) {
			return nil
		}
		a := newAttempt(h, e, id, item.Result)
		a.modelChannels = item.ModelChannels
		m.remember(h.Name, m.history[h.Name], a, decision{code: item.Code}, item.Dispatch)
		switch item.Result {
		case policy.Block, policy.Release:
			k := banKey{targetID(h), e.Service, e.Scope, e.IP}
			if item.Result == policy.Release {
				if !e.Time.Before(m.blocks[k]) {
					delete(m.blocks, k)
				}
			} else if now.Sub(received) <= 15*time.Minute && len(m.blocks) < 4096 {
				m.blocks[k] = e.Time
			}
		default:
			if item.Principal == "" || now.Sub(received) > 10*time.Minute || item.Mapping != correlationTarget(h) {
				return nil
			}
			if h.Adaptive() {
				m.correlator.ObserveAt(item.Mapping, item.Principal, e, active, received)
			}
			if site, ok := m.model.(interface{ Tracking() bool }); ok && !site.Tracking() {
				return nil
			}
			if item.Model && m.model != nil {
				m.observe(item.Principal, e, h, nil)
			}
		}
		return nil
	})
}

func newAttempt(h policy.Host, e event.Record, id string, r policy.Result) attempt {
	user := e.User
	if h.Platform == "windows" && slices.Contains(h.Native(), e.Service) {
		user = strings.ToLower(user)
	}
	return attempt{
		session: e.Session, process: e.SSHProcess, sudoFailures: e.SudoFailures,
		instance: h.Instance, id: id, user: user, ip: e.IP, service: e.Service,
		action: e.Action, scope: e.Scope, clientID: e.ClientID,
		when: e.Time, result: r, login: behavior.IsLogin(e),
	}
}

func deliveryState(item *incidents.Event, live, messengerLive bool) {
	if item.Suppressed {
		return
	}
	state := func(enabled bool) string {
		if enabled {
			return "pending"
		}
		return "preview"
	}
	if item.Route == "alarm" || item.Route == "both" {
		item.Alarm = state(live)
	}
	if item.Route == "messenger" || item.Route == "both" {
		item.Messenger = state(messengerLive)
	}
}

func (d decision) risk() string {
	if d.assessment != nil {
		return d.assessment.Risk
	}
	if d.code == "" {
		return "low"
	}
	if d.warning {
		return "medium"
	}
	return "critical"
}

func (m *Monitor) record(h policy.Host, e event.Record, id string, r, display policy.Result, cooldown time.Duration, targets notificationTargets, log *slog.Logger) (decision, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	live, messengerLive := targets.alarm != nil, targets.messenger != nil
	if m.archive != nil {
		if m.restoreNeeded {
			if err := m.restore(); err != nil {
				return decision{}, err
			}
			m.restoreNeeded = false
		}
		seen, err := m.archive.Exists(id)
		if err != nil {
			return decision{}, err
		}
		if seen {
			return decision{repeated: true}, nil
		}
	}
	d := m.decide(h, e, id, r, cooldown, live, messengerLive, log)
	if m.archive == nil {
		return d, nil
	}
	list := m.history[h.Name]
	if len(list) == 0 || list[len(list)-1].id != id {
		return d, nil
	}
	a := list[len(list)-1]
	item := incidents.Event{
		ID: id, At: e.Time.UTC(), Host: h.Name, Service: e.Service, Action: e.Action,
		Account: e.User, IP: e.IP, IPOrigin: d.origin, Scope: e.Scope, Result: string(display), Risk: d.risk(),
		Rule: d.code, Reason: d.reason, Route: d.route, Suppressed: d.repeated,
	}
	// Use precisely the identity resolved at ingestion. Unlinked local
	// accounts must not share a training session across host generations.
	if site, ok := m.model.(interface{ Tracking() bool }); ok && site.Tracking() && e.User != "" {
		key := d.principal
		if key == "" {
			key = h.Principal(e)
		}
		if strings.Contains(key, "\x00") && !strings.HasPrefix(key, "directory\x00") {
			key = correlationTarget(h) + "\x00" + key
		}
		item.TrainingKey = fmt.Sprintf("%x", sha256.Sum256([]byte("training\x00"+key)))
		item.Successful = d.usedModel && e.Success && !e.Observed
	}
	if h.Adaptive() {
		principal := d.principal
		if principal == "" && e.Service == "ssh" {
			// Session and sudo records belong in the timeline but must never
			// become additional login or model observations during replay.
			principal = h.Principal(e)
		}
		if !strings.Contains(principal, "\x00") || strings.HasPrefix(principal, "directory\x00") {
			item.Principal = principal
		}
	}
	if d.assessment != nil {
		item.Reason = strings.Join(d.assessment.Reasons, " · ")
		if d.code == "ssh_key" && d.assessment.Code == "" {
			item.Reason = d.reason + " · " + item.Reason
		}
	}
	if d.modelOnly != 0 {
		channel := map[string]string{"alarm": "Alarm", "messenger": "Messenger", "both": "Alarm und Messenger"}[d.modelOnly.route()]
		item.Reason += " · " + channel + " über die Regel „Ungewöhnliche Ereignisfolge“"
	}
	if item.Reason == "" {
		item.Reason = r.Text()
	}
	if item.Route == "" {
		item.Route = "local"
	}
	item.Analysis = d.analysis(item.Risk)
	if item.Risk == "medium" && item.Rule != "" {
		// Isolate decisions across host replacements, device and identity
		// changes and transitions between preview and live channels.
		context, _ := json.Marshal([]any{correlationTarget(h), h.Platform, h.Detection, r,
			e.ClientID, e.Device, e.SSHKey, e.Session, e.SSHProcess, e.Observed, e.Success,
			d.principal, d.directory, item.Reason, item.Analysis.Score, item.Analysis.Sequence,
			live, messengerLive, targets.mode, targets.revision})
		// Authentication thresholds and model warnings keep their own
		// escalation logic. Extra signals must never disappear in a series.
		bundle := h.Adaptive() && item.Analysis.Score == 30 && d.failedAttempts == 0 &&
			d.sudoFailures == 0 && !d.sequenceHint && d.modelOnly == 0 &&
			d.assessment != nil && len(d.assessment.Reasons) == 1 &&
			!slices.ContainsFunc(d.predictions, func(v incidents.ModelValue) bool { return v.Unusual })
		p, err := m.archive.Recognize(item, string(context), bundle, cooldown)
		if err != nil {
			log.Warn("Mustervergleich nicht verfügbar, reguläre Versandregel bleibt aktiv")
		} else {
			item.Pattern, d.pattern = p, p
			if p.Reason != "" {
				d.repeated, item.Suppressed = true, true
				// Neither the live nor the restored cooldown may advance for
				// an event that never initiated a delivery.
				a.code, a.dispatch = "", ""
				list[len(list)-1] = a
			}
		}
	}
	deliveryState(&item, live, messengerLive)
	replay := e
	replay.SSHKey, replay.Device = "", ""
	replay.ID = id
	b, err := json.Marshal(resumeEvent{
		Host: h.Name, Instance: h.Instance, Event: replay, Result: r,
		Code: a.code, Dispatch: a.dispatch, ModelChannels: a.modelChannels, Principal: d.principal,
		Mapping: correlationTarget(h), Model: d.usedModel,
	})
	if err == nil {
		err = m.archive.Add(item, b)
	}
	if err != nil {
		m.restoreNeeded = true
		log.Error("Sicherheitsereignis konnte nicht dauerhaft gespeichert werden")
		return decision{}, errors.New("Ereignisdatenbank nicht beschreibbar")
	}
	if d.learning != nil {
		applied := m.store.Assess(h, e, r, *d.learning)
		d.assessment.Full = applied.Full
		// Only sample routine exec exits after durable storage. The bounded
		// per-host history is reset on a new host generation. A quiet exit
		// never renews the window or changes any notification decision.
		if e.Service == "docker" && e.Action == "exec_die" && item.Risk == "low" &&
			d.code == "" && !applied.Full && item.Reason == behavior.LearningReason {
			d.quietExit = slices.ContainsFunc(list[:len(list)-1], func(prev attempt) bool {
				if !prev.loggedExit || prev.scope != e.Scope {
					return false
				}
				age := e.Time.Sub(prev.when)
				return age >= 0 && age < 15*time.Minute
			})
			list[len(list)-1].loggedExit = !d.quietExit
		}
	}
	return d, nil
}
