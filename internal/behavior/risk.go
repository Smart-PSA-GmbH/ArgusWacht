// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package behavior

import (
	"crypto/rand"
	"fmt"
	"slices"
	"strings"
	"time"

	"feuerwache.local/monitor/internal/event"
	"feuerwache.local/monitor/internal/policy"
)

type Context struct {
	Signals
	FailedAttempts     int // Consecutive failed logins on this target, including this event.
	BruteForce         bool
	WarningAt, AlarmAt int
	Directory          string
	AfterBan           bool
	ForeignIP          bool
	WebBeforeLogin     bool
	Unusual            bool
	ModelConflict      bool
}

type Assessment struct {
	Risk         string
	Code         string
	Reasons      []string
	SequenceHint bool
	Learned      bool
	Full         bool
}

func (a *Assessment) flag(code, reason string) {
	if a.Code == "" {
		a.Code = code
	}
	a.Reasons = append(a.Reasons, reason)
}

const (
	BruteForceCode = "brute_force"
	LearningReason = "Lernphase, keine weiteren Auffälligkeiten"
	SequenceReason = "Ungewöhnliche Ereignisfolge im lokalen Modell"
	SSHKeyReason   = "SSH-Anmeldung mit Benutzerschlüssel"
	webLoginHint   = "Anmeldung nach auffälligen Webanfragen von derselben IP-Adresse innerhalb von zehn Minuten. Geteilte Adresse möglich"
)

// BruteForceRisk distinguishes a rejected login from a possible compromise.
func BruteForceRisk(success bool, threshold int) Assessment {
	a := Assessment{Risk: "critical"}
	if success {
		a.flag("possible_account_takeover", fmt.Sprintf("Mögliche Kontoübernahme nach mindestens %d Fehlanmeldungen", threshold))
	} else {
		a.flag(BruteForceCode, fmt.Sprintf("Brute-Force-Verdacht nach mindestens %d Fehlanmeldungen innerhalb von zehn Minuten", threshold))
	}
	return a
}

// LoginFailure uses the same warning threshold for adaptive and manual hosts.
func LoginFailure(attempts, threshold int) Assessment {
	if threshold == 0 {
		threshold = failureThreshold
	}
	if attempts < threshold {
		return Assessment{Risk: "low", Reasons: []string{policy.Failed.Text()}}
	}
	a := Assessment{Risk: "medium"}
	a.flag("repeated_login_failures", fmt.Sprintf("%d fehlgeschlagene Anmeldungen innerhalb von zehn Minuten", attempts))
	return a
}

// Only confirmed events with no warning can contribute observations.
// The local clock controls both the learning period and distinct-day counts.
func (s *Store) Assess(h policy.Host, e event.Record, r policy.Result, ctx Context) Assessment {
	return s.assess(h, e, r, ctx, true)
}

// Preview computes the decision for the archive without counting an event
// the sender might have to retry. Assess applies learning after persistence.
func (s *Store) Preview(h policy.Host, e event.Record, r policy.Result, ctx Context) Assessment {
	return s.assess(h, e, r, ctx, false)
}

func (s *Store) assess(h policy.Host, e event.Record, r policy.Result, ctx Context, learn bool) Assessment {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now().UTC()
	b := s.data.Hosts[h.Name]
	if b == nil || b.Platform != h.Platform || b.Instance != h.Instance {
		if learn && b != nil {
			s.count -= len(b.Profiles)
		}
		b = &baseline{Platform: h.Platform, Instance: h.Instance, Started: now}
		if learn {
			s.data.Hosts[h.Name] = b
			s.dirty = true
		}
	}
	p := pattern(h, e)
	var exact *Profile
	for i := range b.Profiles {
		if b.Profiles[i].Pattern == p && !expired(b.Profiles[i], now) {
			exact = &b.Profiles[i]
			break
		}
	}
	a := Assessment{Risk: "low", Learned: exact != nil && exact.Approved}
	a.evaluate(h, e, r, p, b, ctx, now)
	if a.Risk != "low" || !e.Success || e.Observed || r == policy.Block || r == policy.Release || ctx.Unusual || ctx.ModelConflict {
		return a
	}
	if now.Sub(e.Time) > 24*time.Hour || e.Time.After(now.Add(5*time.Minute)) {
		a.Reasons = append(a.Reasons, "Zeitstempel außerhalb des Lernfensters")
		return a
	}
	if !learn || ctx.ForeignIP {
		return a
	}
	if exact == nil {
		prev := len(b.Profiles)
		b.Profiles = slices.DeleteFunc(b.Profiles, func(p Profile) bool { return expired(p, now) })
		s.count -= prev - len(b.Profiles)
		if len(b.Profiles) >= perHost || s.count >= maxPatterns {
			a.Full = true
			a.Reasons = append(a.Reasons, "Profilspeicher voll, Muster nicht gespeichert")
			return a
		}
		b.Profiles = append(b.Profiles, Profile{Pattern: p, ID: rand.Text()})
		exact = &b.Profiles[len(b.Profiles)-1]
		s.count++
	}
	if exact.Last.IsZero() || now.Truncate(24*time.Hour).After(exact.Last.Truncate(24*time.Hour)) {
		exact.Days++
	}
	exact.Count++
	exact.Last = now
	s.dirty = true
	return a
}

func (a *Assessment) evaluate(h policy.Host, e event.Record, r policy.Result, p Pattern, b *baseline, c Context, now time.Time) {
	switch {
	case r == policy.Block || r == policy.Release:
		a.Reasons = []string{r.Text()}
		return
	case e.Observed:
		if r != policy.ObservedAllowed {
			a.Risk = "medium"
			a.flag(string(policy.ObservedDenied), policy.ObservedDenied.Text())
		} else {
			a.Reasons = []string{r.Text()}
		}
		return
	case c.BruteForce:
		*a = BruteForceRisk(e.Success, c.AlarmAt)
		if c.WebBeforeLogin {
			a.Reasons = append(a.Reasons, webLoginHint)
		}
		return
	case !e.Success:
		if IsLogin(e) {
			*a = LoginFailure(c.FailedAttempts, c.WarningAt)
			return
		}
		a.Reasons = []string{policy.Failed.Text()}
		return
	case r == policy.OutsideNetwork:
		a.Risk = "critical"
		a.flag(string(r), r.Text())
		return
	case c.Escalation:
		a.Risk = "critical"
		a.flag("escalation_after_failures", "Mehrere Fehlanmeldungen, erfolgreiche Anmeldung und anschließende privilegierte Aktion")
		return
	case c.LateralSecrets:
		a.Risk = "critical"
		a.flag("lateral_secrets", "Verknüpfte Identität greift nach Zugriff auf mehrere Server auf Kubernetes-Secrets zu")
		return
	}
	// Incomplete attribution never proves a breach. Directory records can
	// lag behind a reactivation, so that signal also requires review.
	weight := 0
	warn := func(points int, code, reason string) {
		a.flag(code, reason)
		weight += points
	}
	switch {
	case r == policy.MissingAccount || r == policy.MissingIP || r == policy.MissingClient:
		warn(4, string(r), r.Text())
	case e.Service == "mqtt" && e.ClientID == "":
		warn(4, string(policy.MissingClient), policy.MissingClient.Text())
	case p.Network == "" && (e.Service == "ssh" || e.Service == "rdp" || e.Service == "network"):
		warn(4, string(policy.MissingIP), policy.MissingIP.Text())
	case e.Service == "kubernetes" && e.User == "system:anonymous":
		warn(6, "anonymous_access", "Anonymer Zugriff auf Kubernetes")
	}
	if c.Directory == "disabled" {
		warn(6, "disabled_account", "Erfolgreicher Zugriff trotz deaktiviert gemeldetem Konto")
	}
	if c.AfterFailures {
		warn(6, "success_after_failures", "Erfolgreiche Anmeldung nach mindestens drei Fehlversuchen")
	}
	if c.WebBeforeLogin {
		warn(4, "web_before_login", webLoginHint)
	}
	if c.SharedSource {
		warn(6, "shared_source_secrets", "Zugriff auf Kubernetes-Secrets nach Zugriffen von derselben IP auf mehrere Server")
	}
	if c.AfterBan {
		warn(5, "access_after_ban", "Erfolgreicher Zugriff nach gemeldeter IP-Sperre")
	}
	// Earlier findings (e.g. a disabled account) already had priority over
	// model notifications. Keep their routing unchanged.
	a.SequenceHint = c.Unusual && a.Code == ""
	if r != policy.Allowed {
		switch {
		case e.Service == "mqtt" && e.Action == "subscribe" && strings.ContainsAny(e.Scope, "+#"):
			warn(4, "mqtt_wildcard", "Unbekanntes MQTT-Abonnement mit Platzhalter")
		case e.Service == "docker" && slices.Contains([]string{"exec_create", "exec_start", "destroy", "kill", "update"}, e.Action):
			warn(4, "container_review", "Sensible Containeraktion ohne Zuordnung zum ausführenden Konto")
		case privilegeAssignment(e):
			warn(5, "privilege_change", "Ungeprüfte Änderung von Berechtigungen")
		case readsSecrets(e) || e.Service == "kubernetes" && strings.HasSuffix(e.Scope, "/exec"):
			warn(5, "sensitive_resource", "Ungeprüfter Zugriff auf sensible Kubernetes-Ressource")
		case e.Service == "keycloak" && e.Action != "login":
			warn(4, "admin_action", "Ungeprüfte administrative Änderung in Keycloak")
		}
	}
	if !a.Learned {
		weight += a.deviation(b, p, now, c.Directory == "active" || r == policy.Allowed)
	}
	if c.ModelConflict {
		a.Reasons = append(a.Reasons, "Abweichende Modellbewertungen, keine Übernahme ins Lernprofil")
	}
	// Adapt sensitivity for combinations. A new network on its own stays
	// local at every setting. Strong signals above always reach review.
	threshold := 3
	switch h.Sensitivity {
	case "low":
		threshold = 4
	case "high":
		threshold = 2
	}
	if h.Critical {
		threshold = max(2, threshold-1)
	}
	// Select the rule that would fire without the predictor. Only the risk
	// level may increase when the sequence adds evidence to that finding.
	if weight >= threshold && a.Code == "" {
		a.Code = "behavior_change"
	}
	if c.Unusual {
		if a.Code == "" && e.SSHKey != "" {
			a.Code = "ssh_key"
			a.Reasons = slices.Insert(a.Reasons, 0, SSHKeyReason)
		}
		if a.Code == "" {
			a.Code = "unusual_sequence"
			a.Reasons = slices.Insert(a.Reasons, 0, SequenceReason)
		} else {
			a.Reasons = append(a.Reasons, SequenceReason)
		}
		weight += 4
	}
	if weight >= threshold {
		a.Risk = "medium"
		if weight >= 6 || h.Critical {
			a.Risk = "high"
		}
	}
	if len(a.Reasons) == 0 {
		switch {
		case r == policy.Allowed:
			a.Reasons = []string{r.Text()}
		case a.Learned:
			a.Reasons = []string{"Bestätigtes lokales Verhaltensmuster"}
		case b.elapsed(now) < learningDays:
			a.Reasons = []string{LearningReason}
		default:
			a.Reasons = []string{"Keine weiteren Auffälligkeiten"}
		}
	}
}

// Measure the frequency of each feature for this account and service.
// Give each day one vote per pattern so a burst cannot dominate. Reviewed
// references take priority. After warm-up, recurring observations can only
// add deviation signals, never exempt sensitive actions or other rules.
func (a *Assessment) deviation(b *baseline, p Pattern, now time.Time, active bool) int {
	mature := b.elapsed(now) >= learningDays
	type distribution struct{ total, network, period, action, device int }
	var reviewed, recurring distribution
	knownService, knownNetwork := false, false
	for _, sample := range b.Profiles {
		if sample.Service != p.Service || expired(sample, now) || !sample.Approved && (!mature || sample.Days < 3) {
			continue
		}
		knownService = true
		if sample.Network == p.Network {
			knownNetwork = true
		}
		if sample.User != p.User || p.Service == "keycloak" && p.Scope != sample.Scope {
			continue
		}
		d := &recurring
		if sample.Approved {
			d = &reviewed
		}
		n := min(learningDays, sample.Days)
		d.total += n
		if sample.Network == p.Network {
			d.network += n
		}
		if sample.Period == p.Period {
			d.period += n
		}
		if sample.Action == p.Action && sample.Scope == p.Scope {
			d.action += n
		}
		if sample.ClientID == p.ClientID && sample.Device == p.Device {
			d.device += n
		}
	}
	d := reviewed
	if d.total == 0 {
		d = recurring
	}
	if d.total == 0 {
		if knownService && mature && !active {
			a.Reasons = append(a.Reasons, "Konto ohne bisheriges Vergleichsmuster für diesen Dienst")
			if !knownNetwork && p.Network != "" {
				a.Reasons = append(a.Reasons, "Neues Quellnetz für diesen Dienst")
				return 3
			}
			return 2
		}
		return 0
	}
	rare := func(n int) bool { return n*20 < d.total }
	points := 0
	if rare(d.network) && p.Network != "" {
		points++
		a.Reasons = append(a.Reasons, "Ungewohntes Quellnetz")
	}
	if rare(d.period) {
		points++
		a.Reasons = append(a.Reasons, "Ungewohnte Uhrzeit")
	}
	if rare(d.action) {
		points += 2
		a.Reasons = append(a.Reasons, "Ungewohnte Aktion oder Ressource")
	}
	if rare(d.device) {
		points += 2
		a.Reasons = append(a.Reasons, "Ungewohntes Gerät oder MQTT-Client")
	}
	return points
}
