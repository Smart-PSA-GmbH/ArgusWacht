// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

// Package lanalarm distributes alerts and notices over the local network.
// The listener is separate from all administrative APIs.
package lanalarm

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"time"

	"feuerwache.local/monitor/internal/policy"
)

const (
	maxDevices = 64
	maxPending = 256
	lifetime   = 15 * time.Minute
)

type Alarm struct {
	ID      string    `json:"id"`
	Title   string    `json:"title"`
	Host    string    `json:"host"`
	Service string    `json:"service"`
	Time    time.Time `json:"time"`
	Status  string    `json:"status"`
}

type pending struct {
	Alert Alarm    `json:"alert"`
	For   []string `json:"for"`
}

// Older queues contain rejected and unconfirmed critical alarms.
func (p pending) notice() bool { return p.Alert.Status == "local_notice" }

type device struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Hash string `json:"hash"`
}

type settings struct {
	Revision    int       `json:"revision"`
	Enabled     bool      `json:"enabled"`
	Address     string    `json:"address,omitempty"`
	Certificate []byte    `json:"certificate,omitempty"`
	Key         []byte    `json:"key,omitempty"`
	Devices     []device  `json:"devices,omitempty"`
	Queue       []pending `json:"queue,omitempty"`
}

type invitation struct {
	hash, name string
	expires    time.Time
}

type Hub struct {
	tests      map[string]probe
	bridgeIP   string
	mu         sync.Mutex
	path       string
	cfg        settings
	invite     invitation
	appInvites map[string]invitation
	appActive  func(string) (bool, error)
	nextPrune  time.Time
	seen       map[string]time.Time
	changed    chan struct{}
	server     *http.Server
	log        *slog.Logger
	closed     bool
	now        func() time.Time
}

func Open(dir string, log *slog.Logger) (*Hub, error) {
	return openHub(dir, log, "")
}

func OpenBridge(dir string, log *slog.Logger, ip string) (*Hub, error) {
	if !private(ip) {
		return nil, errors.New("Private LAN-Adresse fehlt")
	}
	return openHub(dir, log, ip)
}

func openHub(dir string, log *slog.Logger, ip string) (*Hub, error) {
	h := &Hub{bridgeIP: ip, path: filepath.Join(dir, "mobile.json"), log: log, changed: make(chan struct{}), seen: make(map[string]time.Time), now: func() time.Time { return time.Now().UTC() }}
	h.cfg.Revision = 1
	info, err := os.Lstat(h.path)
	if errors.Is(err, os.ErrNotExist) {
		return h, nil
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() > 4<<20 || runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("Datei und private Zugriffsrechte der App-Einstellungen prüfen")
	}
	raw, err := os.ReadFile(h.path)
	if err != nil || policy.DecodeJSON(raw, &h.cfg) != nil || h.cfg.Revision < 1 || len(h.cfg.Devices) > maxDevices || len(h.cfg.Queue) > maxPending || !private(h.cfg.Address) {
		return nil, errors.New("Ungültige Einstellungen der lokalen Alarmierung")
	}
	h.Tick()
	return h, nil
}

// All mutations of configuration, registrations and pending receipts are
// committed atomically before a client can observe the change. Caller holds mu.
func (h *Hub) commit(next settings) error {
	dir := filepath.Dir(h.path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".mobile-*")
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
	if err = os.Rename(f.Name(), h.path); err != nil {
		return err
	}
	h.cfg = next
	h.wake()
	return nil
}

func (h *Hub) wake() {
	close(h.changed)
	h.changed = make(chan struct{})
}

func (h *Hub) Close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.closed = true
	h.stop()
	h.wake()
}

func (h *Hub) stop() {
	clear(h.tests)
	h.invite = invitation{}
	clear(h.appInvites)
	if h.server != nil {
		_ = h.server.Close()
		h.server = nil
	}
}

func secret() string {
	var b [32]byte
	rand.Read(b[:])
	return base64.RawURLEncoding.EncodeToString(b[:])
}
func digest(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func (h *Hub) Tick() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return
	}
	now := h.now()
	for id, probe := range h.tests {
		if !now.Before(probe.alarm.Time.Add(lifetime)) {
			delete(h.tests, id)
		}
	}
	if !now.Before(h.invite.expires) {
		h.invite = invitation{}
	}
	h.pruneApps(now)
	if len(h.cfg.Queue) > 0 && expired(h.cfg.Queue[0], now) {
		next := h.cfg
		next.Queue = remaining(next.Queue, now, "", "")
		if err := h.commit(next); err != nil {
			h.log.Error("Abgelaufene App-Alarme konnten nicht entfernt werden")
		}
	}
	if h.cfg.Enabled && h.server == nil {
		if err := h.listen(h.cfg); err != nil {
			h.log.Warn("Lokale Alarmierung wartet auf die konfigurierte LAN-Adresse oder ein gültiges Zertifikat")
		}
	}
}

func expired(p pending, now time.Time) bool {
	return !now.Before(p.Alert.Time.Add(lifetime)) || p.Alert.Time.After(now.Add(time.Minute))
}

// Removing a device also removes its pending receipts. A newly enrolled
// device must never be granted access to an older incident.
func remaining(queue []pending, now time.Time, deviceID, incidentID string) []pending {
	var result []pending
	for _, p := range queue {
		if expired(p, now) {
			continue
		}
		if deviceID != "" && (incidentID == "" || p.Alert.ID == incidentID) {
			p.For = slices.DeleteFunc(slices.Clone(p.For), func(id string) bool { return id == deviceID })
		}
		if len(p.For) > 0 {
			result = append(result, p)
		}
	}
	return result
}

// NotificationStatus reports configuration and listener readiness. A registered
// device may be offline, even if the local listener is ready.
func (h *Hub) NotificationStatus() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	switch {
	case !h.cfg.Enabled:
		return "off"
	case !h.active(h.server):
		return "unavailable"
	case len(h.cfg.Devices) == 0:
		return "waiting"
	default:
		return "ready"
	}
}

// Enqueue snapshots the intended recipients without including log lines,
// account identifiers, source IPs or trigger credentials. A temporary listener
// outage does not prevent durable queueing for already registered devices.
func (h *Hub) Enqueue(id, host, service, rule string, critical bool) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.cfg.Enabled {
		return "", nil
	}
	if h.closed {
		return "failed", errors.New("Lokale Alarmierung wurde beendet")
	}
	if len(h.cfg.Devices) == 0 {
		return "no_devices", nil
	}
	now := h.now()
	next := h.cfg
	next.Queue = remaining(next.Queue, now, "", "")
	for _, p := range next.Queue {
		if p.Alert.ID == id {
			return "queued", nil
		}
	}
	full := len(next.Queue) == maxPending
	if full {
		// Prefer the oldest notice. Only another critical alarm can
		// displace a critical alarm when the entire queue is critical.
		i := slices.IndexFunc(next.Queue, pending.notice)
		if i == -1 {
			if !critical {
				return "failed", errors.New("App-Warteschlange vollständig mit kritischen Alarmen belegt")
			}
			i = 0
		}
		next.Queue = slices.Delete(next.Queue, i, i+1)
	}
	status, title := "local_notice", "Hinweis der Zentrale"
	if critical {
		status, title = "local", "Kritischer Sicherheitsvorfall"
	}
	if name := policy.RuleTitle(rule); name != "" {
		title = name
	}
	p := pending{Alert: Alarm{ID: id, Title: title, Host: host, Service: service, Time: now, Status: status}}
	for _, d := range next.Devices {
		p.For = append(p.For, d.ID)
	}
	next.Queue = append(next.Queue, p)
	if err := h.commit(next); err != nil {
		return "failed", fmt.Errorf("App-Meldung konnte nicht gespeichert werden: %w", err)
	}
	if full {
		h.log.Error("App-Warteschlange voll, eine offene Meldung verworfen")
	}
	h.log.Info("Meldung für lokale Geräte bereitgestellt", "devices", len(p.For), "critical", critical)
	return "queued", nil
}
