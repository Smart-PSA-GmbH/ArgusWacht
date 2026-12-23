// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

// Package provider monitors a fixed set of public provider status pages.
package provider

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"time"

	"feuerwache.local/monitor/internal/policy"
)

const interval = 5 * time.Minute

var ErrConflict = errors.New("Anbieter-Einstellungen wurden geändert. Bitte neu laden")
var errSettings = errors.New("Anbieter-Einstellungen und private Dateirechte prüfen")

type Provider struct {
	SupportsOutageOnly bool      `json:"supports_outage_only"`
	Rules              *Rules    `json:"rules,omitempty"`
	ID                 string    `json:"id"`
	Name               string    `json:"name"`
	URL                string    `json:"url"`
	Scope              string    `json:"scope"`
	Enabled            bool      `json:"enabled"`
	Status             string    `json:"status"`
	CheckedAt          time.Time `json:"checked_at,omitzero"`
	UpdatedAt          time.Time `json:"updated_at,omitzero"`
	Affected           []string  `json:"affected,omitempty"`
	Failed             bool      `json:"failed,omitempty"`
}

type View struct {
	Revision        int        `json:"revision"`
	Demo            bool       `json:"demo"`
	Providers       []Provider `json:"providers"`
	IntervalSeconds int        `json:"interval_seconds"`
}

// Only fixed labels and normalized statuses leave this package in a notification.
type Change struct {
	Rules            policy.Rules
	ID, Name, Status string
	At               time.Time
}

// A pending incident with zero Since has already triggered its initial
// notification but needs a new uninterrupted confirmation window.
type incident struct {
	State string    `json:"state"`
	Since time.Time `json:"since,omitzero"`
}

func (i incident) valid() bool {
	switch i.State {
	case "clear":
		return i.Since.IsZero()
	case "pending":
		return true
	case "escalated":
		return !i.Since.IsZero()
	}
	return false
}

// Only fresh provider reports advance an incident. Changes in severity do not
// reset the clock, and a failed check can never cause a recovery or an alarm.
func (i incident) observe(status string, now time.Time, delay time.Duration) (incident, string) {
	switch status {
	case "operational":
		if i.State != "clear" {
			return incident{State: "clear"}, status
		}
	case "degraded", "outage":
		switch i.State {
		case "clear":
			return incident{State: "pending", Since: now}, status
		case "pending":
			if i.Since.IsZero() || now.Before(i.Since) {
				i.Since = now
			} else if now.Sub(i.Since) >= max(interval, delay) {
				i.State = "escalated"
				return i, i.State
			}
		}
	default: // unknown or maintenance
		if i.State == "pending" {
			i.Since = time.Time{}
		}
	}
	return i, ""
}

// Keep rule overrides independent from monitoring and never store feed contents.
type settings struct {
	Rules    map[string]Rules    `json:"rules,omitempty"`
	Revision int                 `json:"revision"`
	Enabled  map[string]incident `json:"enabled"`
}

type watch struct {
	view    Provider
	changed chan struct{}
	cancel  context.CancelFunc
}

type Monitor struct {
	mu      sync.Mutex
	path    string
	demo    bool
	running bool
	cfg     settings
	items   map[string]*watch
	client  *http.Client
}

func Open(dir string, demo bool) (*Monitor, error) {
	m := &Monitor{
		path: filepath.Join(dir, "providers.json"), demo: demo,
		cfg:   settings{Revision: 1, Enabled: make(map[string]incident)},
		items: make(map[string]*watch), client: newClient(),
	}
	for _, src := range catalog {
		pageURL := src.base + "/"
		if src.path == convoyPlan {
			pageURL = src.base + "/status"
		}
		m.items[src.id] = &watch{
			view:    Provider{ID: src.id, Name: src.name, URL: pageURL, Scope: src.scope, Status: "disabled", SupportsOutageOnly: src.path != instatus},
			changed: make(chan struct{}),
		}
	}
	if demo {
		now := time.Now().UTC()
		for _, item := range m.items {
			item.view.Enabled, item.view.Status = true, "operational"
			item.view.CheckedAt, item.view.UpdatedAt = now, now
		}
		p := &m.items["ise"].view
		p.Status, p.Affected = "degraded", []string{"Beispieldienst"}
		return m, nil
	}
	if dir == "" {
		return nil, errSettings
	}
	info, err := os.Lstat(m.path)
	if errors.Is(err, os.ErrNotExist) {
		return m, nil
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() > 8192 || runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0 {
		return nil, errSettings
	}
	raw, err := os.ReadFile(m.path)
	var cfg settings
	if err != nil || policy.DecodeJSON(raw, &cfg) != nil || cfg.Revision < 1 || cfg.Revision == math.MaxInt || cfg.Enabled == nil {
		return nil, errSettings
	}
	for id, rules := range cfg.Rules {
		if item := m.items[id]; item == nil || rules.validate(item.view) != nil {
			return nil, errSettings
		}
	}
	for id, marker := range cfg.Enabled {
		item := m.items[id]
		if item == nil || !marker.valid() {
			return nil, errSettings
		}
		item.view.Enabled, item.view.Status = true, "unknown"
	}
	m.cfg = cfg
	return m, nil
}

func (m *Monitor) View() View {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.view()
}

func (m *Monitor) view() View {
	v := View{Revision: m.cfg.Revision, Demo: m.demo, IntervalSeconds: int(interval / time.Second)}
	for _, src := range catalog {
		p := m.items[src.id].view
		p.Affected = slices.Clone(p.Affected)
		if rules, ok := m.cfg.Rules[src.id]; ok {
			p.Rules = &rules
		}
		v.Providers = append(v.Providers, p)
	}
	return v
}

// Caller holds mu. Commit the new configuration or incident marker before
// starting a request or handing off a notification.
func (m *Monitor) commit(next settings) error {
	dir := filepath.Dir(m.path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return errSettings
	}
	f, err := os.CreateTemp(dir, ".providers-*")
	if err != nil {
		return errSettings
	}
	defer os.Remove(f.Name())
	if err = json.NewEncoder(f).Encode(next); err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil || os.Rename(f.Name(), m.path) != nil {
		return errSettings
	}
	m.cfg = next
	return nil
}

func (m *Monitor) Set(revision int, id string, enabled bool) (View, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	item := m.items[id]
	switch {
	case m.demo:
		return View{}, errors.New("Anbieter in der Demo nur zur Ansicht")
	case item == nil:
		return View{}, errors.New("Unbekannter Anbieter")
	case revision != m.cfg.Revision:
		return View{}, ErrConflict
	case item.view.Enabled == enabled:
		return m.view(), nil
	case revision >= math.MaxInt-1:
		return View{}, errSettings
	}
	next := m.cfg
	next.Revision++
	next.Enabled = maps.Clone(next.Enabled)
	status := "disabled"
	if enabled {
		next.Enabled[id] = incident{State: "clear"}
		status = "unknown"
	} else {
		delete(next.Enabled, id)
	}
	if err := m.commit(next); err != nil {
		return View{}, err
	}
	if item.cancel != nil {
		item.cancel()
	}
	close(item.changed)
	item.changed = make(chan struct{})
	p := item.view
	item.view = Provider{ID: p.ID, Name: p.Name, URL: p.URL, Scope: p.Scope, Enabled: enabled, Status: status, SupportsOutageOnly: p.SupportsOutageOnly}
	return m.view(), nil
}

// Each provider has an independent schedule and cancellation context. A slow
// endpoint cannot block another provider. No mutex is held during notification.
func (m *Monitor) Run(ctx context.Context, notify func(context.Context, Change), delay func() time.Duration) {
	m.mu.Lock()
	if m.demo || m.running {
		m.mu.Unlock()
		return
	}
	m.running = true
	m.mu.Unlock()
	var wg sync.WaitGroup
	for _, src := range catalog {
		wg.Go(func() { m.runOne(ctx, src, notify, delay) })
	}
	wg.Wait()
	m.mu.Lock()
	m.running = false
	m.mu.Unlock()
}

func (m *Monitor) runOne(ctx context.Context, src source, notify func(context.Context, Change), delay func() time.Duration) {
	for ctx.Err() == nil {
		m.mu.Lock()
		item := m.items[src.id]
		generation := item.changed
		if !item.view.Enabled {
			m.mu.Unlock()
			select {
			case <-generation:
				continue
			case <-ctx.Done():
				return
			}
		}
		active, cancel := context.WithCancel(ctx)
		item.cancel = cancel
		m.mu.Unlock()
		result, err := fetch(active, m.client, src)
		wait := interval
		if delay != nil && err == nil {
			wait = delay()
		}
		change, send := m.record(active, item, generation, result, err, wait)
		// Start the interval after the observation. A faster second response
		// must not fall just short of the five-minute confirmation window.
		tick := time.NewTimer(interval)
		if send && active.Err() == nil && notify != nil {
			notify(active, change)
		}
		cancel()
		select {
		case <-ctx.Done():
			tick.Stop()
			return
		case <-generation:
			tick.Stop()
		case <-tick.C:
		}
	}
}

func (m *Monitor) record(ctx context.Context, item *watch, generation chan struct{}, result report, err error, delay time.Duration) (Change, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if ctx.Err() != nil || generation != item.changed || !item.view.Enabled {
		return Change{}, false
	}
	p := &item.view
	p.CheckedAt = time.Now().UTC()
	p.Failed, p.Status, p.Affected = true, "unknown", nil
	if err != nil {
		result = report{status: "unknown"}
	}
	before := m.cfg.Enabled[p.ID]
	observed := result.status
	rules, custom := m.cfg.Rules[p.ID]
	if custom {
		delay = time.Duration(rules.Minutes) * time.Minute
		if rules.OutageOnly && observed == "degraded" {
			// A partial recovery cannot confirm a full outage or claim normal operation.
			observed = "unknown"
		}
	}
	after, notification := before.observe(observed, p.CheckedAt, delay)
	if before != after {
		next := m.cfg
		next.Enabled = maps.Clone(next.Enabled)
		next.Enabled[p.ID] = after
		if m.commit(next) != nil {
			// A local write failure also interrupts a pending confirmation.
			if before.State == "pending" {
				m.cfg.Enabled[p.ID] = incident{State: "pending"}
			}
			return Change{}, false
		}
	}
	if err != nil {
		return Change{}, false
	}
	p.UpdatedAt, p.Failed, p.Status, p.Affected = p.CheckedAt, false, result.status, result.affected
	change := Change{ID: p.ID, Name: p.Name, Status: notification, At: p.CheckedAt}
	if custom && notification != "" {
		change.Rules = rules.policy()
	}
	return change, notification != ""
}
