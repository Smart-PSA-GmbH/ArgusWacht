// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package lanalarm

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"regexp"
	"slices"
	"time"

	"github.com/skip2/go-qrcode"
)

var (
	ErrConflict = errors.New("Geräteliste wurde geändert. Bitte neu laden.")
	alias       = regexp.MustCompile("^[a-z][a-z0-9_-]{0,31}$")
)

type DeviceView struct {
	TestStatus   string     `json:"test_status,omitempty"`
	TestTime     *time.Time `json:"test_time,omitempty"`
	TestCritical bool       `json:"test_critical"`
	ID           string     `json:"id"`
	Name         string     `json:"name"`
	LastSeen     *time.Time `json:"last_seen,omitempty"`
}
type View struct {
	Revision  int          `json:"revision"`
	Enabled   bool         `json:"enabled"`
	Addresses []string     `json:"addresses"`
	Address   string       `json:"address"`
	Listening bool         `json:"listening"`
	Devices   []DeviceView `json:"devices"`
	Pending   int          `json:"pending"`
	Pairing   bool         `json:"pairing"`
	QR        string       `json:"qr,omitempty"`
	Expires   *time.Time   `json:"expires,omitempty"`
}

type Change struct {
	Critical  *bool  `json:"critical,omitempty"`
	Revision  int    `json:"revision"`
	Operation string `json:"operation"`
	Address   string `json:"address,omitempty"`
	Name      string `json:"name,omitempty"`
	ID        string `json:"id,omitempty"`
}

func (h *Hub) View() View {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.view()
}
func (h *Hub) view() View {
	v := View{Revision: h.cfg.Revision, Enabled: h.cfg.Enabled, Address: h.cfg.Address, Addresses: h.addresses(),
		Listening: h.server != nil, Devices: []DeviceView{}, Pairing: h.now().Before(h.invite.expires)}
	for _, d := range h.cfg.Devices {
		item := DeviceView{ID: d.ID, Name: d.Name}
		if at, ok := h.seen[d.ID]; ok {
			item.LastSeen = &at
		}
		if probe, ok := h.tests[d.ID]; ok {
			item.TestTime = &probe.alarm.Time
			item.TestStatus = probe.status(h.now())
			item.TestCritical = probe.alarm.Status == "test_critical"
		}
		v.Devices = append(v.Devices, item)
	}
	for _, p := range h.cfg.Queue {
		if !expired(p, h.now()) {
			v.Pending++
		}
	}
	return v
}

func (h *Hub) Change(c Change) (View, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed || c.Revision != h.cfg.Revision {
		return View{}, ErrConflict
	}
	invalid := errors.New("Ungültige Änderung der lokalen Alarmierung")
	if c.Address != "" && c.Operation != "enable" || c.ID != "" && c.Operation != "revoke" && c.Operation != "test" || c.Name != "" && c.Operation != "pair" {
		return View{}, invalid
	}
	if c.Operation == "test" {
		return h.test(c)
	}
	if c.Critical != nil {
		return View{}, invalid
	}
	next := h.cfg
	next.Revision++
	var invite invitation
	var png []byte
	switch c.Operation {
	case "enable":
		if next.Enabled || !private(c.Address) || !slices.Contains(h.addresses(), c.Address) {
			return View{}, errors.New("Eine eigene private LAN-Adresse der Zentrale auswählen")
		}
		if next.Address != c.Address || len(next.Devices) == 0 {
			next.Address = c.Address
			next.Devices = nil
			next.Queue = nil
			if err := generateIdentity(&next, h.now()); err != nil {
				return View{}, errors.New("LAN-Zertifikat konnte nicht erstellt werden")
			}
		}
		next.Enabled = true
		if err := h.listen(next); err != nil {
			return View{}, errors.New("Lokale Alarmierung konnte nicht starten. LAN-Adresse, Port 9643 und Zertifikat prüfen. Bei abgelaufenem Zertifikat Geräte entfernen und neu koppeln.")
		}
	case "disable":
		if !next.Enabled {
			return View{}, invalid
		}
		next.Enabled = false
		next.Queue = nil
	case "pair":
		if !next.Enabled || h.server == nil || !alias.MatchString(c.Name) {
			return View{}, errors.New("Lokale Alarmierung einschalten und einen technischen Gerätenamen mit bis zu 32 Zeichen wählen")
		}
		if len(next.Devices) >= maxDevices || slices.ContainsFunc(next.Devices, func(d device) bool { return d.Name == c.Name }) {
			return View{}, errors.New("Gerätename bereits vergeben oder 64 Geräte registriert")
		}
		code := secret()
		invite = invitation{hash: digest(code), expires: h.now().Add(2 * time.Minute), name: c.Name}
		raw, _ := json.Marshal(map[string]any{"v": 1, "url": "https://" + net.JoinHostPort(next.Address, port), "pin": digest(string(next.Certificate)), "code": code})
		var err error
		png, err = qrcode.Encode(string(raw), qrcode.Medium, 480)
		if err != nil {
			return View{}, errors.New("QR-Code konnte nicht erstellt werden")
		}
	case "cancel":
		if !next.Enabled {
			return View{}, invalid
		}
	case "revoke":
		next.Devices = slices.DeleteFunc(slices.Clone(next.Devices), func(d device) bool { return d.ID == c.ID })
		if len(next.Devices) == len(h.cfg.Devices) {
			return View{}, invalid
		}
		next.Queue = remaining(next.Queue, h.now(), c.ID, "")
	default:
		return View{}, invalid
	}
	if err := h.commit(next); err != nil {
		if c.Operation == "enable" {
			h.stop()
		}
		return View{}, errors.New("App-Einstellungen konnten nicht gespeichert werden")
	}
	h.invite = invite
	if !next.Enabled {
		h.stop()
	}
	if c.Operation == "revoke" {
		delete(h.seen, c.ID)
		delete(h.tests, c.ID)
	}
	if c.Operation == "enable" {
		clear(h.seen)
	}
	v := h.view()
	if png != nil {
		v.QR = base64.StdEncoding.EncodeToString(png)
		v.Expires = &invite.expires
	}
	return v, nil
}
