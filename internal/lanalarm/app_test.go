// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package lanalarm

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

func appPair(t *testing.T, h *Hub, ticket *AppTicket, want int) (string, string) {
	t.Helper()
	raw := fmt.Sprintf(`{"code":%q}`, ticket.Code)
	w := exchange(h, h.server, "/v1/pair", "", raw)
	if w.Code != want {
		t.Fatalf("pair got %d want %d", w.Code, want)
	}
	var reply struct{ ID, Token string }
	if want == http.StatusOK && (json.Unmarshal(w.Body.Bytes(), &reply) != nil || len(reply.Token) != 43) {
		t.Fatal("invalid receiver response")
	}
	return reply.ID, reply.Token
}

func TestAppTicketsArePersonalAndSingleUse(t *testing.T) {
	h := testHub(t)
	at := h.now()
	h.now = func() time.Time { return at }
	h.BindApps(func(string) (bool, error) { return true, nil })
	one, two := rand.Text(), rand.Text()
	legacy := secret()
	h.invite = invitation{digest(legacy), "old", at.Add(2 * time.Minute)}
	first, status := h.InviteApp(one)
	if status != "ready" || first.Version != 1 || first.URL != "https://"+sampleIP+":9643" ||
		first.Pin != digest(string(h.cfg.Certificate)) || len(first.Code) != 43 {
		t.Fatal("wrong alarm ticket")
	}
	second, _ := h.InviteApp(two)
	replacement, _ := h.InviteApp(one)
	appPair(t, h, first, 401)
	id, token := appPair(t, h, replacement, 200)
	if id != one || !alias.MatchString(h.cfg.Devices[0].Name) {
		t.Fatal("registration did not use the authenticated device")
	}
	appPair(t, h, replacement, 401)
	if ticket, status := h.InviteApp(one); ticket != nil || status != "paired" {
		t.Fatal("existing credential silently replaced")
	}
	if id, _ := appPair(t, h, second, 200); id != two {
		t.Fatal("another device lost its pending invitation")
	}
	appPair(t, h, &AppTicket{Code: legacy}, 200)
	if w := exchange(h, h.server, "/v1/alarms", replacement.Code, ""); w.Code != 401 {
		t.Fatal("ticket used as credential")
	}
	raw, err := os.ReadFile(h.path)
	if err != nil || strings.Contains(string(raw), token) || strings.Contains(string(raw), replacement.Code) ||
		h.cfg.Devices[0].Hash == digest(token) {
		t.Fatal("plain credentials or standalone receiver digest persisted")
	}
	expired, _ := h.InviteApp(rand.Text())
	at = at.Add(2 * time.Minute)
	appPair(t, h, expired, 401)
	h.Tick()
	if len(h.appInvites) != 0 {
		t.Fatal("expired ticket retained")
	}
}

func TestLinkedAlarmSessionLifetime(t *testing.T) {
	h := testHub(t)
	at := h.now()
	h.now = func() time.Time { return at }
	active := true
	var outage error
	h.BindApps(func(string) (bool, error) { return active, outage })
	_, old := enrollDevice(t, h, "legacy")
	one, two := rand.Text(), rand.Text()
	ticket, _ := h.InviteApp(one)
	id, token := appPair(t, h, ticket, 200)
	pending, _ := h.InviteApp(two)
	if status, err := h.Enqueue(sampleID, "gate", "ssh", "brute_force", true); err != nil || status != "queued" {
		t.Fatal(status, err)
	}
	check := func(token string, want int) {
		t.Helper()
		w := exchange(h, h.server, "/v1/alarms", token, "")
		if w.Code != want || (want == 200) != strings.Contains(w.Body.String(), sampleID) {
			t.Fatalf("poll returned %d, want %d", w.Code, want)
		}
	}
	check(token, 200)
	outage = errors.New("store unavailable")
	check(token, 503)
	check(old, 200)
	appPair(t, h, pending, 503)
	at = at.Add(time.Minute)
	h.Tick()
	outage = nil
	check(token, 200)
	active = false
	check(token, 401)
	appPair(t, h, pending, 401)
	if exchange(h, h.server, "/v1/received", token, `{"id":"`+sampleID+`"}`).Code != 401 {
		t.Fatal("invalidated device acknowledged an alarm")
	}
	at = at.Add(time.Minute)
	h.Tick()
	if len(h.cfg.Devices) != 1 || len(h.cfg.Queue) != 1 || len(h.cfg.Queue[0].For) != 1 || h.cfg.Queue[0].For[0] == id {
		t.Fatal("stale registration or receipt not pruned")
	}
	check(old, 200)
	active = true
	pending, _ = h.InviteApp(two)
	h.UnlinkApp(two)
	appPair(t, h, pending, 401)
	ticket, _ = h.InviteApp(one)
	_, token = appPair(t, h, ticket, 200)
	h.BindApps(nil)
	check(token, 503)
	h.UnlinkApp(one)
	check(token, 401)
	check(old, 200)
}

func TestAppTicketLimitsAndDisable(t *testing.T) {
	h := testHub(t)
	h.BindApps(func(string) (bool, error) { return true, nil })
	first, _ := h.InviteApp(rand.Text())
	second, _ := h.InviteApp(rand.Text())
	for i := 1; i < maxDevices; i++ {
		h.cfg.Devices = append(h.cfg.Devices, device{ID: secret()[:22], Name: fmt.Sprintf("old-%d", i)})
	}
	appPair(t, h, first, 200)
	appPair(t, h, second, 409)
	if ticket, status := h.InviteApp(rand.Text()); status != "full" || ticket != nil || len(h.cfg.Devices) != maxDevices {
		t.Fatal("device limit bypassed")
	}
	if _, err := h.Change(Change{Revision: h.cfg.Revision, Operation: "disable"}); err != nil {
		t.Fatal(err)
	}
	if ticket, status := h.InviteApp(rand.Text()); status != "disabled" || ticket != nil || len(h.appInvites) != 0 {
		t.Fatal("disabled listener retained an invitation")
	}
}
