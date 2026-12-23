// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package lanalarm

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"slices"
	"time"
)

// Tests are short-lived and in memory only. They never enter the alarm outbox,
// use its capacity, dispatch an external flow or survive a restart.
type probe struct {
	alarm    Alarm
	received bool
}

func (p probe) status(now time.Time) string {
	if p.received {
		return "received"
	}
	if now.Before(p.alarm.Time) || !now.Before(p.alarm.Time.Add(time.Minute)) {
		return "expired"
	}
	return "pending"
}

// The caller holds mu and has verified the admin session and view revision.
func (h *Hub) test(c Change) (View, error) {
	if !h.active(h.server) || c.Critical == nil || !slices.ContainsFunc(h.cfg.Devices, func(d device) bool { return d.ID == c.ID }) {
		return View{}, errors.New("Für den Test einen gekoppelten Empfänger und eine Meldungsart auswählen")
	}
	now := h.now()
	if last, ok := h.tests[c.ID]; ok && last.status(now) == "pending" {
		return View{}, errors.New("Für dieses Gerät wartet bereits eine Testmeldung")
	}
	var id [12]byte
	rand.Read(id[:])
	a := Alarm{ID: hex.EncodeToString(id[:]), Title: "TEST · Normale Mitteilung", Host: "ArgusWacht", Service: "App", Status: "test", Time: now}
	if *c.Critical {
		a.Title = "PROBEALARM · Kritische Mitteilung"
		a.Status = "test_critical"
	}
	if h.tests == nil {
		h.tests = make(map[string]probe)
	}
	h.tests[c.ID] = probe{alarm: a}
	h.wake()
	return h.view(), nil
}
