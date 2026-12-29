// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package spectrum

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"feuerwache.local/monitor/internal/meshstick"
)

const stale = 45 * time.Second

type Node struct {
	Target
	Ports  []string `json:"ports"`
	Online bool     `json:"online"`
	Error  string   `json:"error"`
}
type Result struct {
	Band
	Reading Reading   `json:"reading"`
	Levels  []float64 `json:"levels"`
	At      string    `json:"at"`
	SweepMS int       `json:"sweep_ms"`
}
type View struct {
	Revision int      `json:"revision"`
	Demo     bool     `json:"demo"`
	Nodes    []Node   `json:"nodes"`
	Bands    []Result `json:"bands"`
}

type contact struct {
	instance    int
	certificate string
	seen        time.Time
	ports       []string
	problem     string
	token       string
}

type Change struct {
	Band   Band
	Stage  string
	Reason string
	At     time.Time
	key    string
}

func (m *Monitor) View() View {
	if m.demo {
		return demoView(time.Now())
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.view(time.Now())
}

func (m *Monitor) view(now time.Time) View {
	v := View{Revision: m.cfg.Revision, Demo: m.demo, Bands: []Result{}}
	locations := m.locations()
	for id, t := range locations {
		n := Node{Target: t, Ports: []string{}}
		c := m.nodes[id]
		switch {
		case t.Paused:
			n.Error = "Client pausiert."
		case c.instance != t.Instance || c.certificate != t.Certificate || now.Sub(c.seen) > stale:
			n.Error = "Keine aktuelle Geräteliste. Verbindung und lokale USB-Freigabe prüfen."
		default:
			n.Online = true
			n.Ports = append(n.Ports, c.ports...)
			n.Error = c.problem
		}
		v.Nodes = append(v.Nodes, n)
	}
	slices.SortFunc(v.Nodes, func(a, b Node) int { return strings.Compare(a.ID, b.ID) })
	for _, s := range m.cfg.Bands {
		r := Result{Band: s.Band, Reading: s.reading, Levels: append([]float64{}, s.levels...), SweepMS: s.sweepMS}
		if !s.last.IsZero() {
			r.At = s.last.UTC().Format(time.RFC3339Nano)
		}
		if t, ok := locations[s.Band.Node]; !ok || !s.matches(t) || t.Paused {
			r.Reading = Reading{Status: "disabled", Reason: "Client pausiert oder Registrierung geändert. Zuordnung prüfen."}
			r.Levels, r.At, r.SweepMS = []float64{}, "", 0
		}
		v.Bands = append(v.Bands, r)
	}
	return v
}

// The receiver sees the grid and optional indices to revisit. Location,
// thresholds, reference model and notification rules stay on the server.
type Job struct {
	Key     string `json:"key"`
	Port    string `json:"port"`
	Profile string `json:"profile"`
	StartHz int64  `json:"start_hz"`
	EndHz   int64  `json:"end_hz"`
	StepHz  int64  `json:"step_hz"`
}

func (j Job) grid() Band {
	return Band{Profile: j.Profile, StartHz: j.StartHz, EndHz: j.EndHz, StepHz: j.StepHz}
}

type Plan struct {
	Token    string    `json:"token"`
	Jobs     []Job     `json:"jobs"`
	Rechecks []Recheck `json:"rechecks,omitempty"`
}

func (p Plan) Valid() bool {
	if !validID.MatchString(p.Token) || len(p.Jobs) > maxPorts || p.Jobs == nil || len(p.Rechecks) > len(p.Jobs) {
		return false
	}
	seen := map[string]bool{}
	grids := map[string]int{}
	for _, j := range p.Jobs {
		if !validID.MatchString(j.Key) || !meshstick.ValidPort(j.Port) || seen[j.Key] || seen[j.Port] || j.grid().validateGrid() != nil {
			return false
		}
		seen[j.Key], seen[j.Port] = true, true
		if len(p.Rechecks) > 0 && j.grid().narrow() {
			grids[j.Key] = len(j.grid().Frequencies())
		}
	}
	for _, focus := range p.Rechecks {
		if len(focus.Indices) == 0 || !meshstick.ValidRechecks(focus.Indices, grids[focus.Key]) {
			return false
		}
		delete(grids, focus.Key)
	}
	return true
}

type Report struct {
	Certificate string          `json:"-"` // Set exclusively from the verified TLS peer.
	Token       string          `json:"token"`
	Ports       []string        `json:"ports"`
	Failed      bool            `json:"failed"`
	Samples     []Sample        `json:"samples"`
	fault       meshstick.Fault `json:"-"` // Local discovery only, never sent by clients.
}
type Sample struct {
	Key     string          `json:"key"`
	SweepMS int             `json:"sweep_ms"`
	Levels  Powers          `json:"levels"`
	Failed  bool            `json:"failed"`
	fault   meshstick.Fault `json:"-"` // Local scan only.
}

type Powers []float64

// encoding/json silently assigns zero to a null float in a slice. Zero
// dBm is an actual reading. Never invent it for a missing measurement.
func (p *Powers) UnmarshalJSON(raw []byte) error {
	if !bytes.Equal(raw, []byte("null")) && bytes.Contains(raw, []byte("null")) {
		return ErrReport
	}
	return json.Unmarshal(raw, (*[]float64)(p))
}

var ErrReport = errors.New("Ungültige Funkmessung")

// No timestamps, host names or free text from clients enter the event archive.
func (m *Monitor) Exchange(node string, instance int, r Report) (Plan, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.exchange(node, instance, r, time.Now())
}

func (m *Monitor) exchange(id string, instance int, r Report, now time.Time) (Plan, error) {
	t, ok := m.locations()[id]
	if m.demo || !ok || t.Instance != instance || t.Certificate != "" && t.Certificate != r.Certificate ||
		len(r.Ports) > maxPorts || len(r.Samples) > maxPorts || (r.Failed && len(r.Ports) > 0) {
		return Plan{}, ErrReport
	}
	p := Plan{Token: rand.Text(), Jobs: []Job{}}
	if t.Paused {
		delete(m.nodes, id)
		for _, s := range m.cfg.Bands {
			if s.Band.Node == id && s.Band.Enabled {
				s.pause(now)
			}
		}
		return p, nil
	}
	seen := map[string]bool{}
	for _, port := range r.Ports {
		if !meshstick.ValidPort(port) || seen[port] {
			return Plan{}, ErrReport
		}
		seen[port] = true
	}
	jobs := map[string]*station{}
	for _, s := range m.cfg.Bands {
		b := s.Band
		if b.Node != id || !s.matches(t) || !b.Enabled {
			continue
		}
		jobs[s.key] = s
		p.Jobs = append(p.Jobs, Job{s.key, b.Port, b.Profile, b.StartHz, b.EndHz, b.StepHz})
	}
	last := m.nodes[id]
	// The one-use token is bound to this authenticated receiver. On reconnect
	// return a fresh plan, never accept a replay or a queued offline sample.
	fresh := last.instance == instance && last.certificate == t.Certificate && r.Token != "" && last.token == r.Token && now.Sub(last.seen) <= stale && now.After(last.seen)
	if !fresh && (r.Token != "" || len(r.Samples) > 0) {
		return Plan{}, ErrReport
	}
	for _, sample := range r.Samples {
		if !validID.MatchString(sample.Key) || seen[sample.Key] || sample.SweepMS < 0 || sample.SweepMS > 45000 {
			return Plan{}, ErrReport
		}
		seen[sample.Key] = true
		s := jobs[sample.Key]
		if s == nil { // An edit may have retired this assignment mid-sweep.
			continue
		}
		if sample.Failed {
			if len(sample.Levels) != 0 {
				return Plan{}, ErrReport
			}
			continue
		}
		if !seen[s.Band.Port] || len(sample.Levels) != len(s.Band.Frequencies()) {
			return Plan{}, ErrReport
		}
		for _, db := range sample.Levels {
			if !(db >= -127.5 && db <= 0) {
				return Plan{}, ErrReport
			}
		}
	}
	var problem string
	if r.Failed {
		problem = "USB-Geräteliste nicht verfügbar. libusb und Zugriffsrechte prüfen."
		if id == Central && r.fault != meshstick.Unknown {
			problem = scanHint(r.fault)
		}
	}
	m.nodes[id] = contact{instance, t.Certificate, now, slices.Clone(r.Ports), problem, p.Token}
	for _, s := range jobs {
		s.paused = false
		switch {
		case problem != "":
			s.offline(problem)
		case !seen[s.Band.Port]:
			s.offline("Kein Empfänger am gewählten USB-Anschluss erkannt. Anschluss und Zuordnung prüfen.")
		case !fresh && !s.last.IsZero(), s.reading.Status == "offline" && !slices.Contains(last.ports, s.Band.Port):
			s.offline("Verbindung neu aufgebaut. Der nächste vollständige Durchlauf steht aus.")
		}
	}
	for _, sample := range r.Samples {
		s := jobs[sample.Key]
		if s == nil {
			continue
		}
		if sample.Failed {
			if seen[s.Band.Port] {
				fault := meshstick.Unknown
				if id == Central {
					fault = sample.fault
				}
				s.offline(scanHint(fault))
			}
			continue
		}
		if !s.last.IsZero() && now.Sub(s.last) > stale {
			s.Model.Interrupt()
		}
		if s.Missing {
			s.Missing = false
			m.notice(s, now, "restored", "Es liegen wieder vollständige Messungen vor. Die Funklage wird separat ausgewertet.")
		}
		s.last, s.levels, s.sweepMS = now, slices.Clone(sample.Levels), sample.SweepMS
		learned := s.reading.Learned
		reading, stage := s.Model.Observe(s.Band, now, s.levels)
		s.reading = reading
		if stage != "" {
			reason := reading.Reason
			if stage == "warning" || stage == "escalated" {
				reason = fmt.Sprintf("%s MHz, %s dBm, seit %d s auffällig. %s Ursache vor Ort prüfen.", mhz(reading.FrequencyHz), decibels(reading.PeakDBM), reading.Seconds, reading.Reason)
			}
			m.notice(s, now, stage, reason)
		}
		if learned != reading.Learned {
			m.dirty = true
			if reading.Learned >= referenceScans {
				m.flush()
			}
		}
	}
	for _, j := range p.Jobs {
		s := jobs[j.Key]
		if s.Band.narrow() && now.Sub(s.last) <= stale {
			if bins := s.Model.recheckIndices(s.levels); len(bins) > 0 {
				p.Rechecks = append(p.Rechecks, Recheck{Key: j.Key, Indices: bins})
			}
		}
	}
	return p, nil
}

func (s *station) offline(reason string) {
	s.Model.Interrupt()
	s.reading = Reading{Status: "offline", Reason: reason, Learned: s.reading.Learned}
	s.levels = nil
	s.sweepMS = 0
}

func (m *Monitor) notice(s *station, now time.Time, stage, reason string) {
	m.dirty = true
	m.flush()
	select {
	case m.notices <- Change{s.Band, stage, reason, now.UTC(), s.key}:
	default:
		m.log.Error("Zu viele gleichzeitige Funkmeldungen. Vorgang manuell prüfen.", "band", s.Band.ID, "stage", stage)
	}
}

func (m *Monitor) flush() {
	if m.dirty && m.save(m.cfg) != nil {
		m.log.Error("Lernstand der Funküberwachung konnte nicht gesichert werden")
	}
}

func (m *Monitor) audit(now time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	locations := m.locations()
	for id, c := range m.nodes {
		if t, ok := locations[id]; !ok || t.Instance != c.instance || t.Certificate != c.certificate || t.Paused || now.Sub(c.seen) > stale {
			delete(m.nodes, id)
		}
	}
	for _, s := range m.cfg.Bands {
		if !s.Band.Enabled {
			continue
		}
		if t, ok := locations[s.Band.Node]; !ok || t.Paused || !s.matches(t) {
			s.pause(now)
			continue
		}
		s.paused = false
		reference := s.last
		if reference.IsZero() {
			reference = s.started
		}
		if now.Sub(reference) > stale {
			// A live receiver may still be reporting a precise USB fault.
			if _, online := m.nodes[s.Band.Node]; !online || s.reading.Status != "offline" {
				s.offline("Seit über 45 Sekunden kein vollständiger Durchlauf. Empfang und Messstelle prüfen.")
			}
			if !s.Missing {
				s.Missing = true
				m.notice(s, now, "missing", "Seit über 45 Sekunden keine vollständige Messung. Stick und Client prüfen. Die Funklage ist unbekannt.")
			}
		}
	}
}

func (m *Monitor) current(c Change) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.locations()[c.Band.Node]
	return ok && !t.Paused && slices.ContainsFunc(m.cfg.Bands, func(s *station) bool { return s.key == c.key && s.matches(t) && s.Band.Enabled })
}

// Send changes in order, independently of USB readers and the web console.
func (m *Monitor) Run(ctx context.Context, notify func(context.Context, Change)) {
	if m.demo {
		return
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-ctx.Done():
				return
			case change := <-m.notices:
				if ctx.Err() == nil && m.current(change) {
					notify(ctx, change)
				}
			}
		}
	}()
	defer func() { <-done; m.mu.Lock(); m.flush(); m.mu.Unlock() }()
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	save := time.NewTicker(time.Minute)
	defer save.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-tick.C:
			m.audit(now)
		case <-save.C:
			m.mu.Lock()
			m.flush()
			m.mu.Unlock()
		}
	}
}
