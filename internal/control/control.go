// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

// Package control manages monitoring switches and the local delivery secrets.
package control

import (
	"context"
	"crypto/cipher"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"feuerwache.local/monitor/internal/flow"
	"feuerwache.local/monitor/internal/policy"
)

var (
	ErrConflict     = errors.New("Einstellungen wurden zwischenzeitlich geändert, bitte neu laden")
	errDeliveryMode = errors.New("Versandmodus und aktivierte GroupAlarm-Versandwege prüfen")
)

type View struct {
	Rules                 []policy.Rule `json:"rules"`
	Revision              int           `json:"revision"`
	Disabled              []string      `json:"disabled"`
	DeliveryMode          string        `json:"delivery_mode"`
	Enabled               bool          `json:"enabled"`
	EndpointSet           bool          `json:"endpoint_set"`
	EndpointHost          string        `json:"endpoint_host"`
	MessengerEnabled      bool          `json:"messenger_enabled"`
	MessengerEndpointSet  bool          `json:"messenger_endpoint_set"`
	MessengerEndpointHost string        `json:"messenger_endpoint_host"`
	Cooldown              int           `json:"cooldown"`
	Demo                  bool          `json:"demo"`
	AllowedOrigin         string        `json:"allowed_origin"`
}

// FlowSettings is only requested when editing the GroupAlarm form.
type FlowSettings struct {
	Revision          int    `json:"revision"`
	Endpoint          string `json:"endpoint"`
	MessengerEndpoint string `json:"messenger_endpoint"`
}

func (c *Control) FlowSettings() FlowSettings {
	c.mu.RLock()
	defer c.mu.RUnlock()
	v := FlowSettings{Revision: c.current.Revision}
	// A demo must never disclose credentials loaded from a live state file.
	if !c.demo || c.path == "" {
		v.Endpoint = c.current.Endpoint
		v.MessengerEndpoint = c.current.MessengerEndpoint
	}
	return v
}

type Patch struct {
	Rules             policy.Rules `json:"rules,omitempty"`
	ConfirmAlarm      bool         `json:"confirm_alarm,omitempty"`
	ConfirmMessenger  bool         `json:"confirm_messenger,omitempty"`
	Revision          int          `json:"revision"`
	Disabled          *[]string    `json:"disabled,omitempty"`
	DeliveryMode      *string      `json:"delivery_mode,omitempty"`
	Enabled           *bool        `json:"enabled,omitempty"`
	Endpoint          *string      `json:"endpoint,omitempty"`
	MessengerEnabled  *bool        `json:"messenger_enabled,omitempty"`
	MessengerEndpoint *string      `json:"messenger_endpoint,omitempty"`
	Cooldown          *int         `json:"cooldown,omitempty"`
}

// Defaults depend on the enabled flows. Only explicit deviations are stored,
// so unchanged configurations remain readable by earlier releases.
type deliveryOverride string

func (d *deliveryOverride) UnmarshalJSON(data []byte) error {
	var value string
	if json.Unmarshal(data, &value) != nil || (value != "both" && value != "groupalarm") {
		return errDeliveryMode
	}
	*d = deliveryOverride(value)
	return nil
}

type settings struct {
	AvailabilityStarts map[string]int               `json:"availability_starts,omitempty"`
	WatchedServices    map[string]map[string]string `json:"watched_services,omitempty"`
	Rules              policy.Rules                 `json:"rules,omitempty"`
	Servers            map[string]managed           `json:"servers,omitempty"`
	WebStarts          map[string]int               `json:"web_starts,omitempty"`
	Revision           int                          `json:"revision"`
	Disabled           []string                     `json:"disabled"`
	DeliveryMode       deliveryOverride             `json:"delivery_mode,omitempty"`
	Enabled            bool                         `json:"enabled"`
	Endpoint           string                       `json:"endpoint"`
	MessengerEnabled   bool                         `json:"messenger_enabled"`
	MessengerEndpoint  string                       `json:"messenger_endpoint"`
	Cooldown           int                          `json:"cooldown"`
}

func (s settings) deliveryMode() string {
	if !s.Enabled && !s.MessengerEnabled {
		return "app"
	}
	if s.DeliveryMode == "" {
		return "fallback"
	}
	return string(s.DeliveryMode)
}

type Control struct {
	web          webInventory
	sourceStatus map[string]map[string]Connection
	running      map[string]RunningServices
	previews     map[string]RunningServices
	connections  map[string]Connection
	vault        cipher.AEAD
	mu           sync.RWMutex
	changes      chan struct{}
	path, origin string
	demo         bool
	known        map[string]bool
	base, hosts  policy.Hosts
	current      settings
	client       *flow.Client
	messenger    *flow.Client
}

func Open(path string, hosts policy.Hosts, allowedOrigin string, demo bool) (*Control, error) {
	if allowedOrigin != "" && !flow.ValidOrigin(allowedOrigin) {
		return nil, errors.New("ungültige Freigabe für das Alarmziel")
	}
	c := &Control{connections: make(map[string]Connection), running: make(map[string]RunningServices), changes: make(chan struct{}), path: path, origin: allowedOrigin, demo: demo, known: make(map[string]bool), base: hosts, hosts: hosts}
	c.sourceStatus = make(map[string]map[string]Connection)
	for host, h := range hosts {
		if demo {
			now := time.Now().UTC()
			names := []string{"fail2ban.service", "mosquitto.service", "ssh.service"}
			if h.Platform == "windows" {
				names = []string{"EventLog", "TermService", "Winmgmt"}
			}
			c.running[host] = RunningServices{State: "ok", Time: now, LastSuccess: &now, Names: names}
		}
		c.known[host] = true
		for _, service := range h.Services() {
			c.known[host+"/"+service] = true
		}
	}
	c.current = settings{Revision: 1, Disabled: []string{}, Cooldown: 300}
	c.current.WebStarts = webStarts(c.current, hosts)
	c.current.AvailabilityStarts = availabilityStarts(c.current, hosts)
	if path == "" {
		return c, nil
	}
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return c, nil
	}
	if err != nil || !info.Mode().IsRegular() || (runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0) {
		return nil, errors.New("Einstellungsdatei und private Zugriffsrechte prüfen")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, errors.New("Einstellungsdatei nicht lesbar")
	}
	defer f.Close()
	raw, err := io.ReadAll(f)
	defer clear(raw)
	var saved settings
	if err != nil || policy.DecodeJSON(raw, &saved) != nil {
		return nil, errors.New("ungültige Einstellungsdatei")
	}
	if saved.DeliveryMode != "" && !saved.Enabled && !saved.MessengerEnabled {
		return nil, errDeliveryMode
	}
	saved.Rules, err = c.current.Rules.With(saved.Rules)
	if err != nil {
		return nil, err
	}
	if demo {
		saved.Enabled = false
		saved.MessengerEnabled = false
		saved.DeliveryMode = ""
	}
	if err := c.apply(saved, false); err != nil {
		return nil, err
	}
	return c, nil
}

// Rules returns an isolated snapshot for evaluating one event.
func (c *Control) Rules() policy.Rules {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return maps.Clone(c.current.Rules)
}

func (c *Control) Enabled(host, service string) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.enabled(host, service)
}

func (c *Control) enabled(host, service string) bool {
	if _, off := slices.BinarySearch(c.current.Disabled, host); off || !c.known[host] || strings.Contains(host, "/") {
		return false
	}
	key := host + "/" + service
	_, off := slices.BinarySearch(c.current.Disabled, key)
	return service == "" || (c.known[key] && !off)
}

// NotificationDelivery snapshots both HTTP senders and their routing policy
// under one lock, so a concurrent change cannot mix two settings revisions.
func (c *Control) NotificationDelivery() (alarm, messenger func(context.Context, flow.Alert) error, cooldown time.Duration, mode string, revision int) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	cooldown = time.Duration(c.current.Cooldown) * time.Second
	if c.demo {
		return nil, nil, cooldown, "app", c.current.Revision
	}
	if c.current.Enabled {
		alarm = c.client.Send
	}
	if c.current.MessengerEnabled {
		messenger = c.messenger.Send
	}
	return alarm, messenger, cooldown, c.current.deliveryMode(), c.current.Revision
}

func (c *Control) Delivery() (func(context.Context, flow.Alert) error, time.Duration) {
	alarm, _, cooldown, _, _ := c.NotificationDelivery()
	return alarm, cooldown
}

// Messenger is independent of alarm delivery and uses the same cooldown.
func (c *Control) Messenger() func(context.Context, flow.Alert) error {
	_, messenger, _, _, _ := c.NotificationDelivery()
	return messenger
}

// Only validated URLs reach the stored settings. Paths and queries can
// contain credentials and must never be copied into a public view.
func endpointHost(raw string) string {
	if raw == "" {
		return ""
	}
	u, _ := url.Parse(raw)
	return u.Hostname()
}

func (c *Control) View() View {
	c.mu.RLock()
	defer c.mu.RUnlock()
	s := c.current
	return View{
		Revision: s.Revision, Disabled: slices.Clone(s.Disabled), DeliveryMode: s.deliveryMode(),
		Enabled:     s.Enabled && !c.demo,
		EndpointSet: s.Endpoint != "", EndpointHost: endpointHost(s.Endpoint),
		MessengerEnabled:     s.MessengerEnabled && !c.demo,
		MessengerEndpointSet: s.MessengerEndpoint != "", MessengerEndpointHost: endpointHost(s.MessengerEndpoint),
		Cooldown: s.Cooldown, Demo: c.demo, AllowedOrigin: c.origin, Rules: s.Rules.View(),
	}
}

func updateDestination(endpoint *string, enabled *bool, newEndpoint *string, newEnabled *bool, confirmed bool) error {
	if newEndpoint != nil && *newEndpoint != *endpoint {
		if newEnabled != nil && *newEnabled && !confirmed {
			return errors.New("Versand an das neue Ziel bestätigen oder das Ziel zunächst ohne Versand speichern")
		}
		*endpoint, *enabled = *newEndpoint, false
	}
	if newEnabled != nil {
		*enabled = *newEnabled
	}
	return nil
}

func (c *Control) Update(p Patch) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	next := c.current
	if p.Revision != next.Revision {
		return ErrConflict
	}
	next.Revision++
	if p.Rules != nil {
		rules, err := next.Rules.With(p.Rules)
		if err != nil {
			return err
		}
		next.Rules = rules
	}
	if p.Disabled != nil {
		next.Disabled = *p.Disabled
	}
	if err := updateDestination(&next.Endpoint, &next.Enabled, p.Endpoint, p.Enabled, p.ConfirmAlarm); err != nil {
		return err
	}
	if err := updateDestination(&next.MessengerEndpoint, &next.MessengerEnabled, p.MessengerEndpoint, p.MessengerEnabled, p.ConfirmMessenger); err != nil {
		return err
	}
	if !next.Enabled && !next.MessengerEnabled {
		next.DeliveryMode = ""
	}
	if p.DeliveryMode != nil {
		switch *p.DeliveryMode {
		case "app", "fallback":
			next.DeliveryMode = ""
		case "both", "groupalarm":
			next.DeliveryMode = deliveryOverride(*p.DeliveryMode)
		default:
			return errDeliveryMode
		}
		if next.deliveryMode() != *p.DeliveryMode {
			return errDeliveryMode
		}
	}
	if p.Cooldown != nil {
		next.Cooldown = *p.Cooldown
	}
	return c.apply(next, true)
}

// Both URLs have already passed flow.NewEndpoint. A GroupAlarm flow is
// identified by its UUID, even with a different query or explicit port 443.
// The one permitted relay origin must use separate decoded, clean paths.
func sameTrigger(alarm, messenger string) bool {
	a, _ := url.Parse(alarm)
	m, _ := url.Parse(messenger)
	if !strings.EqualFold(a.Hostname(), m.Hostname()) {
		return false
	}
	if strings.EqualFold(a.Hostname(), "app.groupalarm.com") {
		return strings.EqualFold(a.Path, m.Path)
	}
	return path.Clean("/"+a.Path) == path.Clean("/"+m.Path)
}

func (c *Control) apply(next settings, persist bool) error {
	if next.Revision < 1 || next.Cooldown < 1 || next.Cooldown > 3600 {
		return errors.New("Revision und Sperrzeit von 1 bis 3600 Sekunden prüfen")
	}
	if next.Enabled && (c.demo || next.Endpoint == "") {
		return errors.New("Versand erfordert ein Alarmziel und den regulären Betrieb")
	}
	if next.MessengerEnabled && (c.demo || next.MessengerEndpoint == "") {
		return errors.New("Versand erfordert ein Messenger-Ziel und den regulären Betrieb")
	}
	hosts, err := c.validateServers(next.Servers)
	if err != nil {
		return err
	}
	known := make(map[string]bool)
	for name, h := range hosts {
		known[name] = true
		for _, service := range h.Services() {
			known[name+"/"+service] = true
		}
	}
	next.Disabled = append([]string{}, next.Disabled...)
	slices.Sort(next.Disabled)
	for i, key := range next.Disabled {
		if !known[key] || (i > 0 && key == next.Disabled[i-1]) {
			return errors.New("unbekannter oder doppelter Rechner oder Dienst")
		}
	}
	for name, s := range next.Servers {
		_, off := slices.BinarySearch(next.Disabled, name)
		if !off && c.connections[name].State == "testing" {
			return errors.New("Vor dem Einschalten den laufenden SSH-Zugangstest abwarten")
		}
		if !off && s.PasswordPending {
			return errors.New("Vor dem Einschalten das Passwort des Dienstkontos unter Server bearbeiten speichern")
		}
		if !c.demo && !off && s.SSHAuth == "password" && s.Fingerprint == "" {
			return errors.New("Vor dem Einschalten unter Einrichten die Serveridentität prüfen und bestätigen")
		}
		if !c.demo && !off && s.Method == "collector" && len(s.Certificate) == 0 {
			return errors.New("Vor dem Einschalten ein Sammlerzertifikat erstellen")
		}
	}
	var client, messenger *flow.Client
	if next.Endpoint != "" {
		var err error
		client, err = flow.NewEndpoint(next.Endpoint, c.origin)
		if err != nil {
			return errors.New("URL des Alarmziels ist ungültig oder nicht freigegeben")
		}
	}
	if next.MessengerEndpoint != "" {
		var err error
		messenger, err = flow.NewEndpoint(next.MessengerEndpoint, c.origin)
		if err != nil {
			return errors.New("URL des Messenger-Ziels ist ungültig oder nicht freigegeben")
		}
		if next.Endpoint != "" && sameTrigger(next.Endpoint, next.MessengerEndpoint) {
			return errors.New("Alarm und Messenger benötigen getrennte HTTP-Trigger")
		}
	}
	if persist {
		c.updateStarts(&next)
	}
	if err := validateWatches(next.WatchedServices, hosts); err != nil {
		return err
	}
	next.AvailabilityStarts = availabilityStarts(next, hosts)
	next.WebStarts = webStarts(next, hosts)
	if persist && c.path != "" && save(c.path, next) != nil {
		return errors.New("Einstellungen konnten nicht gespeichert werden")
	}
	for name, conn := range c.connections {
		_, off := slices.BinarySearch(next.Disabled, name)
		s := next.Servers[name]
		paused := off || !slices.ContainsFunc(s.Inputs(), func(kind string) bool { return inputOn(next, s.Host, kind) })
		if paused && (conn.State == "online" || conn.State == "connecting") || !off && conn.State == "tested" {
			delete(c.connections, name)
		}
	}
	c.invalidateSources(next)
	c.invalidatePreviews(next)
	c.current, c.client, c.messenger = next, client, messenger
	c.hosts, c.known = hosts, known
	c.invalidateWebInventory()
	for name := range c.running {
		if !c.inventoryActive(name) {
			delete(c.running, name)
		}
	}
	close(c.changes)
	c.changes = make(chan struct{})
	return nil
}

func save(path string, next settings) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".settings-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err = json.NewEncoder(f).Encode(next); err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// Changes is closed on the next committed configuration update.
func (c *Control) Changes() <-chan struct{} {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.changes
}
