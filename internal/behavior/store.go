// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

// Package behavior learns local access patterns without granting permissions.
package behavior

import (
	"bytes"
	"cmp"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/netip"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"feuerwache.local/monitor/internal/event"
	"feuerwache.local/monitor/internal/link"
	"feuerwache.local/monitor/internal/policy"
)

const (
	learningDays = 30
	maxPatterns  = 8192
	perHost      = 2048
)

type Pattern struct {
	Host     string `json:"host"`
	Service  string `json:"service"`
	User     string `json:"user"`
	Action   string `json:"action"`
	Scope    string `json:"scope"`
	ClientID string `json:"client_id"`
	Device   string `json:"device,omitempty"`
	Network  string `json:"network"`
	Period   string `json:"period"`
}

type Profile struct {
	Pattern
	ID       string    `json:"id"`
	Approved bool      `json:"approved"`
	Count    int       `json:"count"`
	Days     int       `json:"days"`
	Last     time.Time `json:"last"`
}

type baseline struct {
	Platform string    `json:"platform"`
	Instance int       `json:"instance"`
	Started  time.Time `json:"started"`
	Profiles []Profile `json:"profiles"`
}

type disk struct {
	Version int                  `json:"version"`
	Hosts   map[string]*baseline `json:"hosts"`
}

type HostView struct {
	Name        string     `json:"name"`
	Started     *time.Time `json:"started,omitempty"`
	Days        int        `json:"days"`
	Pending     int        `json:"pending"`
	Approved    int        `json:"approved"`
	Critical    bool       `json:"critical"`
	Sensitivity string     `json:"sensitivity"`
}

type View struct {
	Hosts     []HostView `json:"hosts"`
	Profiles  []Profile  `json:"profiles"`
	Model     string     `json:"model"`
	Directory bool       `json:"directory"`
}

type Change struct {
	Operation string   `json:"operation"`
	IDs       []string `json:"ids"`
}

type Store struct {
	mu    sync.Mutex
	path  string
	now   func() time.Time
	data  disk
	count int
	dirty bool
}

func Open(path string) (*Store, error) {
	s := &Store{path: path, now: time.Now, data: disk{Version: 1, Hosts: make(map[string]*baseline)}}
	if path == "" {
		return s, nil
	}
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil || !info.Mode().IsRegular() || runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0 || info.Size() > 64<<20 {
		return nil, errors.New("Lerndatei und private Zugriffsrechte prüfen")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	invalid := errors.New("ungültige Lerndatei")
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	var saved disk
	if d.Decode(&saved) != nil || d.Decode(new(any)) != io.EOF || saved.Version != 1 || saved.Hosts == nil {
		return nil, invalid
	}
	seen := map[string]bool{}
	for name, b := range saved.Hosts {
		if b == nil || b.Started.IsZero() || len(b.Profiles) > perHost {
			return nil, invalid
		}
		keys := map[Pattern]bool{}
		for _, p := range b.Profiles {
			if p.Host != name || p.Count < p.Days || p.Days < 1 || p.Last.IsZero() || p.ID == "" || seen[p.ID] || keys[p.Pattern] {
				return nil, invalid
			}
			seen[p.ID], keys[p.Pattern] = true, true
			s.count++
		}
	}
	if s.count > maxPatterns {
		return nil, invalid
	}
	s.data = saved
	return s, nil
}

func pattern(h policy.Host, e event.Record) Pattern {
	p := Pattern{Host: h.Name, Service: e.Service, User: e.User, Action: e.Action, Scope: e.Scope, ClientID: e.ClientID, Device: e.Device}
	if h.Platform == "windows" && slices.Contains(h.Native(), e.Service) {
		p.User = strings.ToLower(p.User)
		p.Device = strings.ToLower(p.Device)
	}
	if addr, err := netip.ParseAddr(e.IP); err == nil && !addr.Unmap().IsUnspecified() {
		addr = addr.Unmap()
		bits := 64
		if addr.Is4() {
			bits = 24
		}
		p.Network = netip.PrefixFrom(addr, bits).Masked().String()
	}
	first := e.Time.UTC().Hour() / 6 * 6
	p.Period = fmt.Sprintf("%02d–%02d UTC", first, first+6)
	return p
}

func (b *baseline) elapsed(now time.Time) int {
	return min(learningDays, max(0, int(now.Sub(b.Started)/(24*time.Hour))))
}

func expired(p Profile, now time.Time) bool {
	days := 30
	if p.Approved {
		days = 90
	}
	return now.Sub(p.Last) >= time.Duration(days)*24*time.Hour
}

// Reconcile on startup and configuration changes, including alias reuse.
func (s *Store) reconcile(hosts policy.Hosts, now time.Time) {
	for name, b := range s.data.Hosts {
		h := hosts[name]
		if !h.Adaptive() || h.Instance != b.Instance || h.Platform != b.Platform {
			s.count -= len(b.Profiles)
			delete(s.data.Hosts, name)
			s.dirty = true
			continue
		}
		services := h.Services()
		n := len(b.Profiles)
		b.Profiles = slices.DeleteFunc(b.Profiles, func(p Profile) bool {
			return expired(p, now) || !slices.Contains(services, p.Service)
		})
		if n != len(b.Profiles) {
			s.count -= n - len(b.Profiles)
			s.dirty = true
		}
	}
}

func (s *Store) View(current func() policy.Hosts) View {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now().UTC()
	hosts := current()
	s.reconcile(hosts, now)
	v := View{Hosts: []HostView{}, Profiles: []Profile{}}
	for _, name := range slices.Sorted(maps.Keys(hosts)) {
		h := hosts[name]
		if !h.Adaptive() {
			continue
		}
		hv := HostView{Name: name, Critical: h.Critical, Sensitivity: cmp.Or(h.Sensitivity, "normal")}
		if b := s.data.Hosts[name]; b != nil {
			started := b.Started
			hv.Started = &started
			hv.Days = b.elapsed(now)
			for _, p := range b.Profiles {
				if p.Approved {
					hv.Approved++
				} else {
					hv.Pending++
				}
				v.Profiles = append(v.Profiles, p)
			}
		}
		v.Hosts = append(v.Hosts, hv)
	}
	return v
}

var ErrReview = errors.New("Auswahl ungültig oder bereits geändert. Bitte neu laden.")

// Review commits an exact set of displayed patterns, never a moving query.
// A failed write leaves every previous approval unchanged.
func (s *Store) Review(current func() policy.Hosts, c Change) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(c.IDs) < 1 || len(c.IDs) > 100 || c.Operation != "approve" && c.Operation != "discard" {
		return ErrReview
	}
	s.reconcile(current(), s.now().UTC())
	selected := map[string]bool{}
	for _, id := range c.IDs {
		selected[id] = true
	}
	if len(selected) != len(c.IDs) {
		return ErrReview
	}
	next := disk{Version: 1, Hosts: make(map[string]*baseline)}
	for name, b := range s.data.Hosts {
		copyB := *b
		copyB.Profiles = nil
		for _, p := range b.Profiles {
			if selected[p.ID] {
				delete(selected, p.ID)
				if c.Operation == "discard" {
					continue
				}
				if p.Approved {
					return ErrReview
				}
				p.Approved = true
				p.ID = rand.Text()
			}
			copyB.Profiles = append(copyB.Profiles, p)
		}
		next.Hosts[name] = &copyB
	}
	if len(selected) != 0 {
		return ErrReview
	}
	if err := s.save(next); err != nil {
		return err
	}
	if c.Operation == "discard" {
		s.count -= len(c.IDs)
	}
	s.data = next
	s.dirty = false
	return nil
}

func (s *Store) save(data disk) error {
	if s.path == "" {
		return nil
	}
	buf, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return link.WriteAtomic(s.path, buf)
}

// Flush batches ordinary observations. Manual reviews are persisted immediately.
func (s *Store) Flush(current func() policy.Hosts) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reconcile(current(), s.now().UTC())
	if s.dirty {
		if err := s.save(s.data); err != nil {
			return err
		}
		s.dirty = false
	}
	return nil
}
