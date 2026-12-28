// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package lanalarm

import (
	"crypto/subtle"
	"net"
	"net/http"
	"slices"
	"strings"
	"time"
)

// Prefix the stored digest so a server rolled back to standalone receivers
// cannot accept linked credentials without checking their personal sessions.
const linkedHash = "app:"

type AppTicket struct {
	Version int    `json:"v"`
	URL     string `json:"url"`
	Pin     string `json:"pin"`
	Code    string `json:"code"`
}

func (h *Hub) ticket(code string) AppTicket {
	return AppTicket{1, "https://" + net.JoinHostPort(h.cfg.Address, port), digest(string(h.cfg.Certificate)), code}
}

// The login server supplies the check. Only device IDs cross this boundary,
// never passwords or web/app credentials.
func (h *Hub) BindApps(active func(string) (bool, error)) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.appActive = active
	h.nextPrune = time.Time{}
	h.appInvites = make(map[string]invitation)
}

func (h *Hub) checkApp(id string) int {
	if h.appActive == nil {
		return http.StatusServiceUnavailable
	}
	active, err := h.appActive(id)
	if err != nil {
		return http.StatusServiceUnavailable
	}
	if !active {
		return http.StatusUnauthorized
	}
	return 0
}

// InviteApp replaces only this device's pending ticket. Native receivers
// exchange it for their own credential on the dedicated alarm listener.
func (h *Hub) InviteApp(id string) (*AppTicket, string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.cfg.Enabled {
		return nil, "disabled"
	}
	if !h.active(h.server) || !slices.Contains(h.addresses(), h.cfg.Address) || len(id) != 26 || h.checkApp(id) != 0 {
		return nil, "unavailable"
	}
	now := h.now()
	h.pruneApps(now)
	for _, d := range h.cfg.Devices {
		if d.ID == id {
			return nil, "paired"
		}
	}
	if len(h.cfg.Devices) >= maxDevices {
		return nil, "full"
	}
	code := secret()
	h.appInvites[id] = invitation{hash: digest(code), name: "app-" + strings.ToLower(id[:10]), expires: now.Add(2 * time.Minute)}
	ticket := h.ticket(code)
	return &ticket, "ready"
}

func (h *Hub) matchInvite(hash string) (string, string, int) {
	now := h.now()
	if now.Before(h.invite.expires) && subtle.ConstantTimeCompare([]byte(hash), []byte(h.invite.hash)) == 1 {
		return "", h.invite.name, 0
	}
	for id, invite := range h.appInvites {
		if now.Before(invite.expires) && subtle.ConstantTimeCompare([]byte(hash), []byte(invite.hash)) == 1 {
			return id, invite.name, h.checkApp(id)
		}
	}
	return "", "", http.StatusUnauthorized
}

func (h *Hub) UnlinkApp(id string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.appInvites, id)
	h.removeApps(func(candidate string) bool { return id == candidate })
}

func (h *Hub) pruneApps(now time.Time) {
	for id, invite := range h.appInvites {
		if !now.Before(invite.expires) {
			delete(h.appInvites, id)
		}
	}
	if h.appActive == nil || now.Before(h.nextPrune) {
		return
	}
	h.nextPrune = now.Add(time.Minute)
	h.removeApps(func(id string) bool { return h.checkApp(id) == http.StatusUnauthorized })
}

// A storage outage is temporary. Keep registrations for retry, but reject
// delivery until the account store can confirm their validity again.
func (h *Hub) removeApps(drop func(string) bool) {
	next := h.cfg
	var removed []string
	for _, d := range h.cfg.Devices {
		if strings.HasPrefix(d.Hash, linkedHash) && drop(d.ID) {
			removed = append(removed, d.ID)
			next.Queue = remaining(next.Queue, h.now(), d.ID, "")
		}
	}
	if len(removed) == 0 {
		return
	}
	next.Devices = slices.DeleteFunc(slices.Clone(next.Devices), func(d device) bool { return slices.Contains(removed, d.ID) })
	next.Revision++
	if err := h.commit(next); err != nil {
		h.log.Error("Abgelaufene App-Kopplungen konnten nicht entfernt werden")
		h.wake()
		return
	}
	for _, id := range removed {
		delete(h.seen, id)
		delete(h.tests, id)
	}
}
