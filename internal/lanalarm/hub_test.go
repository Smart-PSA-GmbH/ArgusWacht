// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package lanalarm

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const sampleID = "aba0123456789abcdef12345"
const sampleIP = "192.168.10.17"

func testHub(t *testing.T) *Hub {
	t.Helper()
	h, err := OpenBridge(t.TempDir(), slog.New(slog.DiscardHandler), sampleIP)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	// Synthetic transport sentinel. Unit tests never open a LAN listener.
	h.server = &http.Server{}
	h.cfg.Address = sampleIP
	h.cfg.Enabled = true
	if err := generateIdentity(&h.cfg, h.now()); err != nil {
		t.Fatal(err)
	}
	return h
}
func exchange(h *Hub, s *http.Server, uri, token, body string) *httptest.ResponseRecorder {
	method := http.MethodGet
	if body != "" {
		method = http.MethodPost
	}
	r := httptest.NewRequest(method, uri, strings.NewReader(body))
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.serve(s, w, r)
	return w
}
func enrollDevice(t *testing.T, h *Hub, name string) (string, string) {
	t.Helper()
	code := secret()
	h.invite = invitation{digest(code), name, h.now().Add(time.Minute)}
	body := fmt.Sprintf(`{"code":%q}`, code)
	w := exchange(h, h.server, "/v1/pair", "", body)
	var reply struct{ ID, Token string }
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &reply) != nil || len(reply.Token) != 43 {
		t.Fatal("pairing failed", w.Code)
	}
	if exchange(h, h.server, "/v1/pair", "", body).Code != 401 {
		t.Fatal("invitation reused")
	}
	raw, err := os.ReadFile(h.path)
	if err != nil || strings.Contains(string(raw), code) || strings.Contains(string(raw), reply.Token) {
		t.Fatal("plain device credential stored")
	}
	return reply.ID, reply.Token
}
func TestQRAndServerIdentity(t *testing.T) {
	h := testHub(t)
	at := h.now()
	h.now = func() time.Time { return at }
	if !private(sampleIP) || private("0.0.0.0") || private("203.0.113.1") || private("127.0.0.1") || private("::ffff:192.168.1.1") {
		t.Fatal("private LAN selection")
	}
	id, err := identity(h.cfg, at)
	if err != nil || id.Leaf.VerifyHostname(sampleIP) != nil || id.Leaf.VerifyHostname("192.168.10.21") == nil {
		t.Fatal("invalid SAN", err)
	}
	v, err := h.Change(Change{Revision: 1, Operation: "pair", Name: "fahrzeug-1"})
	if err != nil || !v.Pairing || v.Expires.Sub(at) != 2*time.Minute {
		t.Fatal("invite", err)
	}
	raw, err := base64.StdEncoding.DecodeString(v.QR)
	if err != nil || len(raw) < 8 || string(raw[1:4]) != "PNG" {
		t.Fatal("QR must be PNG")
	}
	if h.View().QR != "" || h.View().Expires != nil {
		t.Fatal("QR disclosed on refresh")
	}
	if _, err := h.Change(Change{Revision: 1, Operation: "cancel"}); err != ErrConflict {
		t.Fatal("stale edit allowed")
	}
	at = at.Add(2 * time.Minute)
	h.Tick()
	if h.View().Pairing || h.invite.hash != "" {
		t.Fatal("expired invite retained")
	}
	if _, err := h.Change(Change{Revision: 2, Operation: "pair", Name: "a-user@example.org"}); err == nil {
		t.Fatal("invalid alias")
	}
}
func TestDeviceQueueIsolation(t *testing.T) {
	h := testHub(t)
	a, first := enrollDevice(t, h, "first")
	_, second := enrollDevice(t, h, "second")
	const list = "/v1/alarms?wait=0"
	const ack = `{"id":"` + sampleID + `"}`
	if exchange(h, h.server, list, secret(), "").Code != 401 {
		t.Fatal("invalid access")
	}
	if exchange(h, h.server, "/api/state", first, "").Code != 404 {
		t.Fatal("admin API reachable")
	}
	for range 2 {
		if status, err := h.Enqueue(sampleID, "gate", "ssh", "brute_force", true); err != nil || status != "queued" {
			t.Fatal(status, err)
		}
	}
	_, late := enrollDevice(t, h, "late")
	read := func(token string) []Alarm {
		t.Helper()
		w := exchange(h, h.server, list, token, "")
		var pending struct{ Alarms []Alarm }
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &pending) != nil {
			t.Fatal(w.Code)
		}
		return pending.Alarms
	}
	if p := read(first); len(p) != 1 || p[0].ID != sampleID || p[0].Status != "local" || len(read(late)) != 0 {
		t.Fatal(p)
	}
	for range 2 {
		if exchange(h, h.server, "/v1/received", first, ack).Code != 204 {
			t.Fatal("invalid receipt")
		}
	}
	if len(read(first)) != 0 || len(read(second)) != 1 || h.View().Pending != 1 {
		t.Fatal("shared receipt")
	}
	if _, err := h.Change(Change{Revision: h.View().Revision, Operation: "revoke", ID: a}); err != nil {
		t.Fatal(err)
	}
	if exchange(h, h.server, list, first, "").Code != 401 {
		t.Fatal("revoked credential accepted")
	}
	if exchange(h, h.server, "/v1/received", second, ack).Code != 204 || h.View().Pending != 0 {
		t.Fatal("receipts retained")
	}
	old := h.server
	if _, err := h.Change(Change{Revision: h.View().Revision, Operation: "disable"}); err != nil {
		t.Fatal(err)
	}
	if exchange(h, old, list, second, "").Code != 503 {
		t.Fatal("disabled status confused with revocation")
	}
	if status, err := h.Enqueue(sampleID, "gate", "ssh", "brute_force", true); err != nil || status != "" || h.View().Pending != 0 {
		t.Fatal("disabled enqueue")
	}
	if h.NotificationStatus() != "off" {
		t.Fatal("disabled listener reported as available")
	}
}
func TestLongPollAndExpiry(t *testing.T) {
	h := testHub(t)
	_, token := enrollDevice(t, h, "mobile")
	s := h.server
	result := make(chan *httptest.ResponseRecorder, 1)
	go func() { result <- exchange(h, s, "/v1/alarms?wait=25", token, "") }()
	if status, err := h.Enqueue(sampleID, "gate", "ssh", "repeated_login_failures", false); err != nil || status != "queued" {
		t.Fatal(status, err)
	}
	select {
	case w := <-result:
		if w.Code != 200 || !strings.Contains(w.Body.String(), "local_notice") {
			t.Fatal("incorrect long poll")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("long poll didn't wake up")
	}
	at := h.now().Add(lifetime)
	h.now = func() time.Time { return at }
	h.Tick()
	raw, err := os.ReadFile(h.path)
	if err != nil || strings.Contains(string(raw), sampleID) || h.View().Pending != 0 {
		t.Fatal("expired incident retained")
	}
}

func TestNotificationReadinessAndPersistence(t *testing.T) {
	h := testHub(t)
	if h.NotificationStatus() != "waiting" {
		t.Fatal("enabled listener with no registrations")
	}
	if status, err := h.Enqueue(sampleID, "gate", "ssh", "", true); status != "no_devices" || err != nil || len(h.cfg.Queue) != 0 {
		t.Fatal("queued without a recipient", status, err)
	}
	id, _ := enrollDevice(t, h, "desk")
	clear(h.seen)
	if h.NotificationStatus() != "ready" {
		t.Fatal("readiness must not require contact from the registered device")
	}
	h.server = nil
	if h.NotificationStatus() != "unavailable" {
		t.Fatal("listener unavailable")
	}
	if status, err := h.Enqueue(sampleID, "gate", "ssh", "", false); status != "queued" || err != nil {
		t.Fatal("cannot queue during listener interruption", status, err)
	}
	raw, err := os.ReadFile(h.path)
	var saved settings
	if err != nil || json.Unmarshal(raw, &saved) != nil || len(saved.Queue) != 1 {
		t.Fatal("queue not persisted")
	}
	first := saved.Queue[0]
	if first.Alert.ID != sampleID || first.Alert.Status != "local_notice" || first.Alert.Title == "Kritischer Sicherheitsvorfall" ||
		len(first.For) != 1 || first.For[0] != id {
		t.Fatal("wrong stored notification")
	}
	// A regular file in place of the parent directory forces subsequent saves to fail.
	h.path = filepath.Join(h.path, "unwritable")
	changed := h.changed
	if status, err := h.Enqueue(sampleID, "other", "other", "", false); status != "queued" || err != nil {
		t.Fatal("duplicate required a second write", status, err)
	}
	if status, err := h.Enqueue("111111111111111111111111", "gate", "ssh", "", true); status != "failed" || err == nil {
		t.Fatal("storage failure reported as success")
	}
	if h.changed != changed || len(h.cfg.Queue) != 1 || h.cfg.Queue[0].Alert != first.Alert {
		t.Fatal("failed write or duplicate altered the visible queue")
	}
}

func TestCriticalFirstAcrossPollLimit(t *testing.T) {
	h := testHub(t)
	id, token := enrollDevice(t, h, "desk")
	// Model a queue restored from disk that already exceeds the 20-item poll limit.
	for i := range 25 {
		h.cfg.Queue = append(h.cfg.Queue, pending{
			Alert: Alarm{ID: fmt.Sprintf("%024x", i), Time: h.now(), Status: "local_notice"},
			For:   []string{id},
		})
	}
	h.cfg.Queue[22].Alert.Status = "unconfirmed"
	h.cfg.Queue[23].Alert.Status = "rejected"
	if status, err := h.Enqueue(sampleID, "gate", "ssh", "brute_force", true); status != "queued" || err != nil {
		t.Fatal(status, err)
	}
	w := exchange(h, h.server, "/v1/alarms", token, "")
	var batch struct{ Alarms []Alarm }
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &batch) != nil || len(batch.Alarms) != 20 {
		t.Fatal("invalid batch")
	}
	if batch.Alarms[0].Status != "unconfirmed" || batch.Alarms[1].Status != "rejected" ||
		batch.Alarms[2].ID != sampleID || batch.Alarms[2].Status != "local" {
		t.Fatal("critical alarm hidden behind ordinary notifications")
	}
	for i, notice := range batch.Alarms[3:] {
		if notice.Status != "local_notice" || notice.ID != fmt.Sprintf("%024x", i) {
			t.Fatal("notice order changed")
		}
	}
}

func TestFullQueueProtectsCriticalAlarms(t *testing.T) {
	h := testHub(t)
	id, _ := enrollDevice(t, h, "desk")
	for i := range maxPending {
		h.cfg.Queue = append(h.cfg.Queue, pending{
			Alert: Alarm{ID: fmt.Sprintf("%024x", i), Time: h.now(), Status: "local"},
			For:   []string{id},
		})
	}
	h.cfg.Queue[0].Alert.Status = "rejected"
	h.cfg.Queue[7].Alert.Status = "local_notice"
	h.cfg.Queue[9].Alert.Status = "local_notice"
	enqueue := func(n int, critical bool, want string) {
		t.Helper()
		status, err := h.Enqueue(fmt.Sprintf("%024x", n), "gate", "ssh", "", critical)
		if status != want || (err != nil) != (want == "failed") || len(h.cfg.Queue) != maxPending {
			t.Fatal("unexpected overflow result", status, err)
		}
	}
	enqueue(maxPending, false, "queued")
	if h.cfg.Queue[7].Alert.ID != fmt.Sprintf("%024x", 8) || h.cfg.Queue[8].Alert.Status != "local_notice" {
		t.Fatal("normal message did not displace the oldest notice")
	}
	enqueue(maxPending+1, true, "queued")
	enqueue(maxPending+2, true, "queued")
	enqueue(maxPending+3, false, "failed")
	if h.cfg.Queue[0].Alert.Status != "rejected" || h.cfg.Queue[maxPending-1].Alert.ID != fmt.Sprintf("%024x", maxPending+2) {
		t.Fatal("normal message displaced a critical alarm")
	}
	enqueue(maxPending+4, true, "queued")
	if h.cfg.Queue[0].Alert.ID != fmt.Sprintf("%024x", 1) {
		t.Fatal("critical overflow did not preserve FIFO order")
	}
}

func TestManualNotificationsAreIsolatedAndExpire(t *testing.T) {
	h := testHub(t)
	at := h.now()
	h.now = func() time.Time { return at }
	id, token := enrollDevice(t, h, "first")
	_, other := enrollDevice(t, h, "second")
	poll := func(auth string) []Alarm {
		t.Helper()
		w := exchange(h, h.server, "/v1/alarms", auth, "")
		var resp struct{ Alarms []Alarm }
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &resp) != nil {
			t.Fatal(w.Code)
		}
		return resp.Alarms
	}
	test := Change{Revision: h.View().Revision, Operation: "test", ID: id}
	if _, err := h.Change(test); err == nil {
		t.Fatal("missing test type")
	}
	critical := true
	test.Critical = &critical
	v, err := h.Change(test)
	if err != nil || v.Revision != test.Revision || v.Devices[0].TestStatus != "pending" || !v.Devices[0].TestCritical || v.Pending != 0 {
		t.Fatal(v, err)
	}
	if _, err = h.Change(test); err == nil {
		t.Fatal("second test slipped past pending probe")
	}
	if len(poll(other)) != 0 {
		t.Fatal("broadcast test")
	}
	p := poll(token)
	if len(p) != 1 || p[0].Status != "test_critical" || len(p[0].ID) != 24 || !strings.HasPrefix(p[0].Title, "PROBEALARM") {
		t.Fatal(p)
	}
	raw, err := os.ReadFile(h.path)
	if err != nil || strings.Contains(string(raw), p[0].ID) {
		t.Fatal("test retained")
	}
	ack := func(auth, incident string) {
		w := exchange(h, h.server, "/v1/received", auth, fmt.Sprintf(`{"id":%q}`, incident))
		if w.Code != 204 {
			t.Fatal(w.Code)
		}
	}
	ack(other, p[0].ID)
	if h.View().Devices[0].TestStatus != "pending" {
		t.Fatal("another device acknowledged this test")
	}
	if status, err := h.Enqueue(sampleID, "gate", "ssh", "brute_force", true); err != nil || status != "queued" {
		t.Fatal(status, err)
	}
	if batch := poll(token); len(batch) != 1 || batch[0].ID != sampleID {
		t.Fatal("test interfered with real delivery", batch)
	}
	ack(token, sampleID)
	if batch := poll(token); len(batch) != 1 || batch[0].ID != p[0].ID {
		t.Fatal(batch)
	}
	ack(token, p[0].ID)
	if len(poll(token)) != 0 || h.View().Devices[0].TestStatus != "received" {
		t.Fatal("test receipt missing")
	}
	critical = false
	if _, err = h.Change(test); err != nil {
		t.Fatal(err)
	}
	normal := poll(token)
	if len(normal) != 1 || normal[0].Status != "test" {
		t.Fatal(normal)
	}
	at = at.Add(time.Minute)
	ack(token, normal[0].ID)
	if len(poll(token)) != 0 || h.View().Devices[0].TestStatus != "expired" {
		t.Fatal("expired test replayed")
	}
}
