// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package monitor

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"feuerwache.local/monitor/internal/behavior"
	"feuerwache.local/monitor/internal/event"
	"feuerwache.local/monitor/internal/flow"
	"feuerwache.local/monitor/internal/incidents"
	"feuerwache.local/monitor/internal/policy"
)

const UnusualThreshold = 0.10

type Scorer interface {
	Score([]string, string) (float64, bool)
	Name() string
	ContextSize() int
}

type Registry interface {
	Host(string) (policy.Host, bool)
}

type Settings interface {
	Enabled(host, service string) bool
	NotificationDelivery() (alarm, messenger func(context.Context, flow.Alert) error, cooldown time.Duration, mode string, revision int)
}

type Directory interface {
	Lookup(host, service, scope, user string) (status, principal string)
}

type LocalNotifier interface {
	Enqueue(id, host, service, rule string, critical bool) (string, error)
}

type Monitor struct {
	// Local must be set before the first event is processed.
	Local         LocalNotifier
	archive       *incidents.Store
	restoreNeeded bool
	store         *behavior.Store
	directory     Directory
	correlator    behavior.Correlator
	hosts         Registry
	log           *slog.Logger
	dir           string
	cfg           Settings
	model         Scorer
	mu            sync.Mutex
	history       map[string][]attempt
	blocks        map[banKey]time.Time
	paths         map[string]trail
	web           webState
}
type banKey struct{ host, service, scope, ip string }
type origin struct{ target, service string }
type trail struct {
	sources []origin
	when    time.Time
	labels  []string
}
type attempt struct {
	instance                                       int
	id, user, ip, service, action, scope, clientID string
	when                                           time.Time
	result                                         policy.Result
	code                                           string
	dispatch                                       string
	modelChannels                                  channels
	login, loggedExit                              bool
	session, process                               string
	sudoFailures                                   int
}

func New(hosts Registry, log *slog.Logger, dir string, cfg Settings, model Scorer) (*Monitor, error) {
	store, _ := behavior.Open("")
	return NewWithBehavior(hosts, log, dir, cfg, model, store, nil)
}

func NewWithBehavior(hosts Registry, log *slog.Logger, dir string, cfg Settings, model Scorer, store *behavior.Store, directory Directory) (*Monitor, error) {
	m := &Monitor{store: store, directory: directory, hosts: hosts, log: log, dir: dir, cfg: cfg, model: model, history: make(map[string][]attempt), blocks: make(map[banKey]time.Time), paths: make(map[string]trail)}
	if dir != "" {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return nil, err
		}
		files, err := os.ReadDir(dir)
		if err != nil {
			return nil, err
		}
		for _, f := range files {
			if strings.HasSuffix(f.Name(), ".pending.json") {
				log.Error("Offenen GroupAlarm-Versand prüfen", "file", f.Name())
			}
		}
	}
	return m, nil
}

// Include the managed target generation in delivery IDs and short-lived
// history. A reused alias must not inherit another machine's incidents.
func targetID(h policy.Host) string {
	if h.Instance == 0 {
		return h.Name
	}
	return fmt.Sprintf("%s@%d", h.Name, h.Instance)
}

func (m *Monitor) activeTarget(target, service string) bool {
	name, _, _ := strings.Cut(target, "@")
	h, ok := m.hosts.Host(name)
	return ok && targetID(h) == target && m.cfg.Enabled(name, service)
}

func (m *Monitor) Process(ctx context.Context, name string, e event.Record) error {
	h, ok := m.hosts.Host(name)
	if !ok {
		return errors.New("unbekannter Host")
	}
	if !m.cfg.Enabled(name, e.Service) {
		return nil
	}
	result, err := h.Evaluate(e)
	if err != nil {
		return err
	}
	if e.Action == "" {
		e.Action = "login"
	}
	if addr, err := netip.ParseAddr(e.IP); err == nil {
		e.IP = addr.Unmap().String()
	}
	id := fmt.Sprintf("%x", sha256.Sum256([]byte(strings.Join([]string{targetID(h), e.Service, e.Scope, e.ID}, "\x00"))))[:24]
	if event.IsWeb(e.Service) {
		return m.processWeb(ctx, h, e, id)
	}
	if e.Service == "docker" {
		if observer, ok := m.cfg.(interface {
			ObserveDocker(string, string, string, time.Time)
		}); ok {
			observer.ObserveDocker(h.Name, e.Scope, e.Action, e.Time)
		}
	}
	display := result
	if h.Adaptive() && (result == policy.UnknownAccount || result == policy.ServiceDenied || result == policy.ActionDenied || result == policy.ContainerReview) {
		display = "adaptive"
	}
	log := m.log.With("host", name, "service", e.Service, "action", e.Action, "scope", e.Scope, "time_utc", e.Time.UTC(), "account", e.User, "ip", e.IP, "result", display, "event_id", id)
	if e.Service == "mqtt" {
		log = log.With("client_id", e.ClientID, "observed", e.Observed)
	}
	if e.Device != "" {
		log = log.With("device", e.Device)
	}
	if e.SSHKey != "" {
		log = log.With("ssh_key", e.SSHKey)
	}
	targets, cooldown := m.targets()
	d, err := m.record(h, e, id, result, display, cooldown, targets, log)
	if err != nil {
		return err
	}
	if d.origin.IPCountryEdition != "" {
		log = log.With("ip_public", true, "ip_country", d.origin.IPCountry, "ip_country_edition", d.origin.IPCountryEdition)
	}
	if d.code != "" {
		log = log.With("rule", d.code, "route", d.route)
	}
	if d.sudoFailures > 0 {
		log = log.With("sudo_failures", d.sudoFailures, "ssh_match", d.sshMatch)
	}
	if d.sequence != "" {
		log = log.With("sequence", d.sequence, "probability", d.probability, "model", m.model.Name())
	}
	if a := d.assessment; a != nil {
		log = log.With("risk", a.Risk, "reasons", a.Reasons)
		if h.Adaptive() {
			log = log.With("directory", d.directory, "learned", a.Learned)
		}
	} else if d.foreignSource() {
		log = log.With("risk", d.risk())
	}
	if d.failedAttempts > 0 {
		log = log.With("failed_attempts", d.failedAttempts)
	}
	if d.repeated {
		// A bundled Messenger event is already in the archive and has a
		// confirmed predecessor. Keep ordinary cooldowns and alarms visible.
		if d.pattern == nil || d.pattern.Reason == "" || d.route != "messenger" || d.risk() != "medium" {
			log.Warn("Wiederholung innerhalb der Sperrzeit", "suppressed", true)
		}
		return nil
	}
	if d.code == "" {
		if a := d.assessment; a != nil {
			if a.Full {
				log.Warn("Profilspeicher voll")
			} else if !d.quietExit {
				log.Info(a.Reasons[0])
			}
		} else {
			log.Info(result.Text())
		}
		return nil
	}
	if d.route == "local" && (d.code == "ssh_key" || result == policy.Block || result == policy.Release) {
		log.Info(d.reason)
		return nil
	}
	if d.warning {
		if h.Adaptive() || d.code != "unusual_sequence" && d.code != "access_after_ban" {
			log.Warn(d.reason, "review_only", true)
		}
	} else {
		if e.Success && e.Action == "login" || d.failures > 0 {
			log = log.With("previous_failures", d.failures)
		}
		log.Warn(d.reason, "incident_id", id)
	}
	return m.notify(ctx, h, e, id, d, targets)
}

func (m *Monitor) notify(ctx context.Context, h policy.Host, e event.Record, id string, d decision, targets notificationTargets) error {
	if d.route == "local" {
		return nil
	}
	name := h.Name
	alert := flow.Alert{IncidentID: id, Timestamp: e.Time.UTC().Format(time.RFC3339), Host: h.Name, Platform: h.Platform, Service: e.Service, Action: e.Action, Reason: d.code}
	build := func(channel channels) flow.Alert {
		a := alert
		reason := d.reason
		if d.modelOnly&channel != 0 {
			a.Reason, reason = "unusual_sequence", behavior.SequenceReason
		}
		if channel == messengerChannels {
			a.Type = flow.WarningType
			if p := d.pattern; p != nil && p.IntervalSeconds > 0 {
				reason += fmt.Sprintf(" · %d Ereignisse seit %s, Abstand ca. %.1f s", p.Count, p.Since.Local().Format("15:04"), p.IntervalSeconds)
			}
			a.Message = fmt.Sprintf("IT-Warnung auf %s. %s. %s. Bitte Vorgang %s prüfen.", name, description(e), reason, id)
		} else {
			outcome := "erfolgreich"
			if event.IsWeb(e.Service) {
				outcome = "beobachtet"
			} else if !e.Success {
				outcome = "fehlgeschlagen"
			} else if e.Observed {
				outcome = "beobachtet"
			}
			a.Message = fmt.Sprintf("IT-Alarm auf %s. %s %s. %s. Vorgang %s.", h.Name, description(e), outcome, reason, id)
			a = a.Button()
		}
		return a
	}
	critical := !event.IsWeb(e.Service) && d.risk() == "critical"
	deliveryErr := m.dispatch(ctx, targets, d.route, critical, build)
	if deliveryErr != nil {
		m.forget(name, id)
	}
	return deliveryErr
}

func description(e event.Record) string {
	if e.Action == "sudo_failure" {
		return "sudo-Authentifizierung"
	}
	switch e.Service {
	case "network":
		return "Netzwerkanmeldung"
	case "interactive":
		return "Lokale Anmeldung oder Entsperrung"
	case "rdp", "ssh":
		return strings.ToUpper(e.Service) + "-Anmeldung"
	case "nginx":
		return "Nginx"
	case "apache":
		return "Apache"
	default:
		return e.Service + " / " + e.Action
	}
}

type decision struct {
	origin              incidents.IPOrigin
	pattern             *incidents.Pattern
	predictions         predictions
	labels              []string
	learning            *behavior.Context
	principal           string
	usedModel           bool
	shortGap            bool
	sequence            string
	probability         float64
	code, reason, route string
	modelOnly           channels
	sequenceHint        bool
	sshMatch            string
	sudoFailures        int
	warning, repeated   bool
	quietExit           bool
	failures            int
	failedAttempts      int
	directory           string
	assessment          *behavior.Assessment
}

type loginSeries struct {
	failures                     int
	warned, alarmed, recentAlarm bool
	foreignWarned                bool
}

// Count one local series, independent of cross-host identity mappings.
// The bounded history already separates servers and generations.
func loginFailures(history []attempt, current attempt, delivery deliveryPolicy) loginSeries {
	const window = 10 * time.Minute
	matches := func(a attempt) bool {
		age := current.when.Sub(a.when)
		return age >= 0 && age <= window && a.login && a.user == current.user && a.ip == current.ip &&
			a.service == current.service && a.scope == current.scope && a.clientID == current.clientID
	}
	// Use event time for out-of-order records, breaking ties by arrival.
	lastSuccess := -1
	for i, a := range history {
		if a.result != policy.Failed && matches(a) && (lastSuccess < 0 || !a.when.Before(history[lastSuccess].when)) {
			lastSuccess = i
		}
	}
	var series loginSeries
	alarmRoute := delivery.key(behavior.BruteForceCode)
	warningRoute := delivery.key("repeated_login_failures")
	foreignRoute := delivery.key("foreign_ip")
	for i, a := range history {
		if a.result != policy.Failed || !matches(a) {
			continue
		}
		if lastSuccess >= 0 {
			t := history[lastSuccess].when
			if a.when.Before(t) || a.when.Equal(t) && i < lastSuccess {
				continue
			}
		}
		series.failures++
		if current.when.Sub(a.when) < window {
			switch a.code {
			case "foreign_ip":
				series.foreignWarned = series.foreignWarned || a.dispatch == foreignRoute
			case "repeated_login_failures":
				series.warned = series.warned || a.dispatch == warningRoute
			case behavior.BruteForceCode:
				series.recentAlarm = true
				series.alarmed = series.alarmed || a.dispatch == alarmRoute
			}
		}
	}
	return series
}

func (m *Monitor) decide(h policy.Host, e event.Record, id string, r policy.Result, cooldown time.Duration, live, messengerLive bool, log *slog.Logger) decision {
	var d decision
	current := newAttempt(h, e, id, r)
	user := current.user
	if !m.activeTarget(targetID(h), e.Service) {
		return decision{repeated: true}
	}
	list := m.history[h.Name]
	if len(list) > 0 && list[0].instance != h.Instance {
		list = nil
	}
	for _, a := range list {
		if a.id == id {
			return decision{repeated: true}
		}
	}
	var rules policy.Rules
	if source, ok := m.cfg.(interface{ Rules() policy.Rules }); ok {
		rules = source.Rules()
	}
	delivery := deliveryPolicy{rules: rules, alarm: live, messenger: messengerLive, cooldown: cooldown}

	if e.Service == "ssh" && (e.Action == "ssh_session" || e.Action == "ssh_closed" || e.Action == "sudo_failure") {
		d = sshActivity(list, current, rules.Get("sudo_failures"), delivery.key("sudo_failures"))
		m.remember(h.Name, list, current, d, delivery.key(d.code))
		return d
	}
	d.origin = incidents.LocateIP(e.IP)
	var context behavior.Context
	context.ForeignIP = d.origin.Foreign()
	context.AlarmAt = rules.Get(behavior.BruteForceCode).Threshold
	context.WarningAt = rules.Get("repeated_login_failures").Threshold
	var series loginSeries
	if current.login {
		series = loginFailures(list, current, delivery)
		ip, _ := netip.ParseAddr(current.ip)
		identified := strings.TrimSpace(user) != "" && ip.IsValid() && !ip.IsUnspecified()
		if r == policy.Failed {
			d.failedAttempts = series.failures + 1
			context.FailedAttempts = d.failedAttempts
			context.BruteForce = identified && d.failedAttempts >= context.AlarmAt
			if context.BruteForce {
				d.repeated = series.alarmed
			} else {
				d.repeated = series.warned || series.recentAlarm
			}
		} else if e.Success && identified && (series.recentAlarm || series.failures >= context.AlarmAt) {
			// A success just after the tenth failure is still critical if the
			// first failure has meanwhile left the rolling window.
			context.BruteForce = true
			d.failures = max(series.failures, context.AlarmAt)
		}
	}
	for key, at := range m.blocks {
		age := e.Time.Sub(at)
		if age > 15*time.Minute {
			delete(m.blocks, key)
			continue
		}
		if age >= 0 && e.Success && key.ip == e.IP && r != policy.Block && r != policy.Release && m.activeTarget(key.host, key.service) {
			context.AfterBan = true
			if !h.Adaptive() {
				log.Warn("Erfolgreicher Zugriff nach gemeldeter IP-Sperre", "blocked_by", strings.SplitN(key.host, "@", 2)[0], "protection", key.service, "review_only", true)
			}
		}
	}
	k := banKey{targetID(h), e.Service, e.Scope, e.IP}
	switch r {
	case policy.Block:
		if len(m.blocks) < 4096 {
			m.blocks[k] = e.Time
		}
	case policy.Release:
		if !e.Time.Before(m.blocks[k]) {
			delete(m.blocks, k)
		}
	default:
		principal := h.Principal(e)
		if h.Adaptive() {
			if m.directory != nil && e.User != "" {
				status, linked := m.directory.Lookup(h.Name, e.Service, e.Scope, e.User)
				context.Directory = status
				if status == "active" && linked != "" && strings.Contains(principal, "\x00") {
					principal = "directory\x00" + linked
				}
			}
			context.Signals = m.correlator.Observe(correlationTarget(h), principal, e, m.correlationChecks())
			if current.login && e.Success && e.User != "" {
				context.WebBeforeLogin = m.recentWeb(e, time.Now())
			}
		}
		d.principal = principal
		if !e.Observed && m.model != nil && e.User != "" {
			if site, ok := m.model.(interface{ Tracking() bool }); ok && !site.Tracking() {
				delete(m.paths, principal)
				break
			}
			d.usedModel = true
			// Include failed logins in the model's sequence, but let the
			// local failure streak determine whether they warrant a warning.
			context.Unusual = m.observe(principal, e, h, &d) && d.failedAttempts == 0
			context.ModelConflict = d.predictions.split()
			if context.Unusual && !h.Adaptive() {
				log.Warn("Ungewöhnliche Ereignisfolge", "model", m.model.Name(), "sequence", d.sequence, "probability", d.probability, "review_only", true)
				d.sequence = ""
			}
		}
	}
	if h.Adaptive() {
		var a behavior.Assessment
		if m.archive != nil {
			a = m.store.Preview(h, e, r, context)
			d.learning = &context
		} else {
			a = m.store.Assess(h, e, r, context)
		}
		d.assessment = &a
		d.directory = context.Directory
		if d.directory == "" {
			d.directory = "unknown"
		}
		if !context.BruteForce {
			d.failures = context.Failures
		}
	} else if context.BruteForce {
		a := behavior.BruteForceRisk(e.Success, context.AlarmAt)
		d.assessment = &a
	} else if d.failedAttempts > 0 {
		a := behavior.LoginFailure(d.failedAttempts, context.WarningAt)
		d.assessment = &a
	}
	if a := d.assessment; a != nil {
		d.sequenceHint = a.SequenceHint
		if a.Risk != "low" {
			d.code, d.reason, d.warning = a.Code, a.Reasons[0], a.Risk != "critical"
		}
	} else {
		// In manual mode a definite grant violation takes precedence.
		switch {
		case r.IsIncident():
			d.code, d.reason = string(r), r.Text()
			d.warning = r == policy.MissingIP || r == policy.MissingAccount || r == policy.ObservedDenied || r == policy.MissingClient || r == policy.ContainerReview
		case context.AfterBan:
			d.code, d.reason, d.warning = "access_after_ban", "Erfolgreicher Zugriff nach gemeldeter IP-Sperre", true
		case e.SSHKey != "":
			d.sequenceHint = context.Unusual
		case context.Unusual:
			d.code, d.reason, d.warning = "unusual_sequence", "Ungewöhnliche Ereignisfolge", true
		}
	}
	if d.code == "" {
		switch {
		case e.SSHKey != "":
			d.code, d.reason, d.warning = "ssh_key", behavior.SSHKeyReason, true
		case r == policy.Block || r == policy.Release:
			d.code, d.reason, d.warning = string(r), r.Text(), true
		}
	}
	// A foreign source warrants review even during learning. Keep the
	// existing rule and delivery channels whenever another finding applies.
	if d.foreignSource() {
		if d.code == "" {
			d.code, d.warning = "foreign_ip", true
			d.reason = policy.RuleTitle(d.code)
			if d.failedAttempts > 0 {
				d.reason = "Fehlanmeldung mit Quell-IP außerhalb Deutschlands"
				d.repeated = d.repeated || series.foreignWarned
			}
		}
		if a := d.assessment; a != nil && a.Risk == "low" {
			a.Risk, a.Code, a.Reasons = "medium", d.code, []string{d.reason}
		}
	}
	d.route = rules.Get(d.code).Route
	key := delivery.key(d.code)
	// Login series handle their own suppression, including the subsequent success.
	if d.failedAttempts == 0 && !context.BruteForce && d.code != "" {
		key = delivery.applyCooldown(&d, &current, list, h.Adaptive(), key)
	}
	m.remember(h.Name, list, current, d, key)
	return d
}

// Ban and release records describe a protection system acting on a target
// address, not a new connection from that address.
func (d decision) foreignSource() bool {
	return d.origin.Foreign() && d.code != string(policy.Block) && d.code != string(policy.Release)
}

func (m *Monitor) remember(host string, list []attempt, current attempt, d decision, key string) {
	if current.action == "ssh_session" && current.process != "" {
		// PAM may assign the audit session after sshd logs Accepted.
		for i := len(list) - 1; i >= 0; i-- {
			old := &list[i]
			if old.process != current.process || old.user != current.user || current.when.Before(old.when) {
				continue
			}
			if old.login && old.result != policy.Failed && old.session == "" && current.when.Sub(old.when) <= time.Minute {
				old.session = current.session
			}
			break
		}
	}
	if len(list) >= 4096 {
		list = list[1:]
	}
	current.dispatch = key
	if !d.repeated && key != "" {
		current.code = d.code
	}
	m.history[host] = append(list, current)
}

func (m *Monitor) observe(principal string, e event.Record, h policy.Host, d *decision) bool {
	unusual := false
	prev := m.paths[principal]
	if e.Time.Before(prev.when) {
		return unusual
	}
	if e.Time.Sub(prev.when) > 10*time.Minute || slices.ContainsFunc(prev.sources, func(s origin) bool { return !m.correlationActive(s.target, s.service) }) {
		prev = trail{}
	}
	site, managed := m.model.(interface {
		PredictSite([]string, string) (incidents.ModelValue, []string)
	})
	token := e.SequenceToken(managed)
	target := correlationTarget(h)
	if d != nil {
		if managed {
			if v, labels := site.PredictSite(prev.labels, token); v.Name != "" {
				d.predictions, d.labels = predictions{v}, labels
				d.shortGap = len(labels) > 1 && !prev.when.IsZero() && e.Time.Sub(prev.when) < time.Minute &&
					len(prev.sources) > 0 && prev.sources[len(prev.sources)-1].target == target
			}
		} else {
			d.predictions = predict(m.model, prev.labels, token)
			if len(d.predictions) > 0 {
				d.labels = append(slices.Clone(prev.labels), token)
			}
		}
		if p, signal := d.predictions.signal(); signal {
			unusual = true
			d.sequence = strings.Join(d.labels, " → ")
			d.probability = p
		}
	}
	if prev.when.IsZero() && len(m.paths) >= 8192 {
		for k, v := range m.paths {
			if e.Time.Sub(v.when) > 10*time.Minute {
				delete(m.paths, k)
			}
		}
		if len(m.paths) >= 8192 {
			return unusual
		}
	}
	labels := append(prev.labels, token)
	sources := append(prev.sources, origin{target, e.Service})
	start := max(0, len(labels)-m.model.ContextSize())
	m.paths[principal] = trail{when: e.Time, labels: labels[start:], sources: sources[start:]}
	return unusual
}
func (m *Monitor) forget(host, id string) {
	// With a durable archive the history reflects the recorded decision.
	// Uncertain attempts stay pending until a receipt is reconciled.
	if m.archive != nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.history[host] = slices.DeleteFunc(m.history[host], func(a attempt) bool { return a.id == id })
}
