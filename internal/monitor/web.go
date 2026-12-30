// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package monitor

import (
	"container/list"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"net/netip"
	"strings"
	"time"

	"feuerwache.local/monitor/internal/event"
	"feuerwache.local/monitor/internal/incidents"
	"feuerwache.local/monitor/internal/policy"
)

const webWindow = 10 * time.Minute

// Each cache has a hard capacity as well as a receipt-time limit. Source
// timestamps must never be able to keep a visitor identifier alive.
type webEntry[K comparable, V any] struct {
	key   K
	at    time.Time
	value V
}

type webCache[K comparable, V any] struct {
	order list.List
	items map[K]*list.Element
}

func (c *webCache[K, V]) prune(before time.Time) {
	for first := c.order.Front(); first != nil; first = c.order.Front() {
		entry := first.Value.(webEntry[K, V])
		if entry.at.After(before) {
			break
		}
		delete(c.items, entry.key)
		c.order.Remove(first)
	}
}

func (c *webCache[K, V]) get(key K) V {
	if elem := c.items[key]; elem != nil {
		return elem.Value.(webEntry[K, V]).value
	}
	var zero V
	return zero
}

func (c *webCache[K, V]) put(key K, value V, now time.Time, limit int) {
	if c.items == nil {
		c.items = make(map[K]*list.Element)
	}
	entry := webEntry[K, V]{key, now, value}
	if elem := c.items[key]; elem != nil {
		elem.Value = entry
		c.order.MoveToBack(elem)
		return
	}
	if len(c.items) >= limit {
		delete(c.items, c.order.Remove(c.order.Front()).(webEntry[K, V]).key)
	}
	c.items[key] = c.order.PushBack(entry)
}

type webSource struct {
	target, service string
	start           int
}

type webRule struct {
	webSource
	site, action string
}

type webPeer [sha256.Size]byte

type webBucket struct {
	webRule
	peer   webPeer
	minute int64
}

type webSignal struct {
	webSource
	at time.Time
}

type webState struct {
	key      []byte
	counts   webCache[webBucket, int]
	seen     webCache[string, bool]
	signals  webCache[webPeer, webSignal]
	notified webCache[webRule, time.Time]
}

func (s *webState) prune(now time.Time) {
	before := now.Add(-webWindow)
	s.counts.prune(before)
	s.signals.prune(before)
	s.seen.prune(before)
	s.notified.prune(now.Add(-time.Hour))
	if len(s.counts.items) == 0 && len(s.signals.items) == 0 {
		clear(s.key)
		s.key = nil
	}
}

// PruneWeb also expires identifiers while no new logs are arriving.
func (m *Monitor) PruneWeb(now time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.web.prune(now)
}

// This key never leaves the running process. No addresses, pseudonyms or
// request data are written to the incident archive or its replay context.
func (s *webState) peer(ip string) webPeer {
	if ip == "" {
		return webPeer{}
	}
	if s.key == nil {
		s.key = make([]byte, 32)
		rand.Read(s.key)
	}
	mac := hmac.New(sha256.New, s.key)
	mac.Write([]byte(ip))
	return webPeer(mac.Sum(nil))
}

func (m *Monitor) webStart(host, service string) int {
	if cfg, ok := m.cfg.(interface{ WebStart(string, string) int }); ok {
		return cfg.WebStart(host, service)
	}
	return 0
}

// Called under m.mu for confirmed adaptive logins only. Address equality
// is a review signal, never proof that two people are the same person.
func (m *Monitor) recentWeb(e event.Record, now time.Time) bool {
	m.web.prune(now)
	addr, err := netip.ParseAddr(e.IP)
	if err != nil || !addr.IsGlobalUnicast() || len(m.web.signals.items) == 0 {
		return false
	}
	signal := m.web.signals.get(m.web.peer(e.IP))
	if signal.at.IsZero() || e.Time.Before(signal.at) || e.Time.Sub(signal.at) > webWindow ||
		!m.activeTarget(signal.target, signal.service) {
		return false
	}
	name, _, _ := strings.Cut(signal.target, "@")
	h, ok := m.hosts.Host(name)
	return ok && h.Adaptive() && m.webStart(name, signal.service) == signal.start
}

func (m *Monitor) processWeb(ctx context.Context, h policy.Host, e event.Record, id string) error {
	targets, cooldown := m.targets()
	var rules policy.Rules
	if config, ok := m.cfg.(interface{ Rules() policy.Rules }); ok {
		rules = config.Rules()
	}
	d, err := m.recordWeb(h, e, id, rules.Get(e.Action), cooldown, targets.alarm != nil, targets.messenger != nil)
	if err != nil || d.code == "" {
		return err
	}
	log := m.log.With("host", h.Name, "service", e.Service, "rule", d.code, "route", d.route, "event_id", id, "time_utc", e.Time.UTC(), "scope", e.Scope)
	if d.origin.IPCountry != "" {
		log = log.With("ip_country", d.origin.IPCountry, "ip_country_edition", d.origin.IPCountryEdition)
	}
	if d.warning {
		log.Warn(d.reason, "risk", "medium")
	} else {
		log.Info(d.reason)
	}
	// The alert only needs a fixed service, action and time.
	return m.notify(ctx, h, event.Record{Service: e.Service, Action: e.Action, Time: e.Time}, id, d, targets)
}

func (m *Monitor) recordWeb(h policy.Host, e event.Record, id string, setting policy.RuleSetting, cooldown time.Duration, alarm, messenger bool) (decision, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	s := &m.web
	s.prune(now)
	target := targetID(h)
	if s.seen.get(id) || !m.activeTarget(target, e.Service) {
		return decision{}, nil
	}
	source := webSource{target, e.Service, m.webStart(h.Name, e.Service)}
	rule := webRule{source, e.Scope, e.Action}
	bucket := webBucket{rule, s.peer(e.IP), e.Time.Unix() / 60}
	prev := s.counts.get(bucket)
	count := prev + e.Count
	var d decision
	threshold := max(1, setting.Threshold)
	crossed := prev < threshold && count >= threshold
	// A site-wide cooldown avoids a separate notification for each address.
	if crossed && now.Sub(s.notified.get(rule)) >= cooldown {
		d.code, d.route, d.reason = e.Action, setting.Route, policy.RuleTitle(e.Action)
		d.warning = setting.Threshold > 0
		if d.warning {
			// Only enrich a threshold finding. Never retain a web visitor's
			// address or prefix, or create a case for a routine page view.
			d.origin = incidents.LocateIP(e.IP)
			d.reason = fmt.Sprintf("%s · %d Treffer in einer Kalenderminute (Schwelle %d)", d.reason, count, threshold)
		}
		if m.archive != nil {
			exists, err := m.archive.Exists(id)
			if err != nil {
				return decision{}, err
			}
			if exists {
				d = decision{}
			} else {
				item := incidents.Event{
					ID: id, Host: h.Name, Service: e.Service, Scope: e.Scope, At: e.Time.UTC(),
					Action: e.Action, Rule: d.code, Route: d.route, Reason: d.reason,
					Result: string(policy.WebObservation), Risk: "low", IPOrigin: d.origin,
				}
				if d.warning {
					item.Risk = "medium"
					// Web thresholds apply per site. Keep this display-only
					// comparison independent of the short-lived peer key.
					context := fmt.Sprintf("web/%s/%d/%d", target, source.start, threshold)
					if d.origin.IPCountry != "" {
						context += "/" + d.origin.IPCountry
					}
					pattern, err := m.archive.Recognize(item, context, false, 0)
					if err != nil {
						m.log.Warn("Mustervergleich für Webmeldungen nicht verfügbar")
					} else {
						item.Pattern = pattern
					}
				}
				item.Analysis = d.analysis(item.Risk)
				deliveryState(&item, alarm, messenger)
				if err := m.archive.Add(item, nil); err != nil {
					return decision{}, err
				}
			}
		}
		s.notified.put(rule, now, now, 4096)
	}
	s.seen.put(id, true, now, 32768)
	s.counts.put(bucket, min(count, 10000000), now, 16384)
	if crossed && h.Adaptive() && e.IP != "" {
		s.signals.put(bucket.peer, webSignal{source, e.Time}, now, 8192)
	}
	return d, nil
}
