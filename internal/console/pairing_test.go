// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package console

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"feuerwache.local/monitor/internal/behavior"
	"feuerwache.local/monitor/internal/control"
	"feuerwache.local/monitor/internal/identity"
	"feuerwache.local/monitor/internal/pairing"
)

const openPairing = `{"operation":"open","name":"win-1","revision":2}`

func pairingDashboard(t *testing.T) (http.Handler, *pairing.Hub) {
	t.Helper()
	const address = "192.0.2.10:9443"
	site := filepath.Join(t.TempDir(), "site")
	if err := identity.Provision(site, "192.0.2.10", nil); err != nil {
		t.Fatal(err)
	}
	tlsConfig, err := identity.Server(filepath.Join(site, "server"))
	if err != nil {
		t.Fatal(err)
	}
	ca, err := os.ReadFile(filepath.Join(site, "server", "ca.pem"))
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := control.Open("", nil, "", false)
	if err != nil {
		t.Fatal(err)
	}
	ingress := &http.Server{TLSConfig: identity.Dynamic(tlsConfig, cfg.Certificates)}
	hub, err := pairing.Attach(t.Context(), ingress, cfg, address, ca)
	if err != nil {
		t.Fatal(err)
	}
	store, err := behavior.Open("")
	if err != nil {
		t.Fatal(err)
	}
	var logs Logs
	learning := Learning{Store: store, Pairing: hub}
	h := HandlerWithLearning(ca, cfg, &logs, "", adminPassword, slog.New(slog.NewJSONHandler(&logs, nil)), learning, address)
	if w := request(h, serverPost(addCollector)); w.Code != 200 {
		t.Fatal("collector registration failed")
	}
	return h, hub
}

func pairingPost(body string) *http.Request {
	r := serverPost(body)
	r.URL.Path = "/api/pairing"
	return r
}

func pairingState(t *testing.T, h http.Handler) *pairing.View {
	t.Helper()
	r := httptest.NewRequest("GET", serverOrigin+"/api/state", nil)
	r.SetBasicAuth("admin", adminPassword)
	w := request(h, r)
	var state struct{ Pairing *pairing.View }
	if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(w.Body.Bytes(), &state) != nil {
		t.Fatal("invalid dashboard pairing state")
	}
	return state.Pairing
}

func TestPairingAPIGuards(t *testing.T) {
	unavailable, _ := dashboard(t, false, adminPassword, "")
	if w := request(unavailable, pairingPost(openPairing)); w.Code != 404 || pairingState(t, unavailable) != nil {
		t.Fatal("pairing was offered without an active hub")
	}
	h, hub := pairingDashboard(t)
	for _, tc := range []struct {
		mutate func(*http.Request)
		want   int
	}{
		{func(r *http.Request) { r.Header.Del("Authorization") }, 401},
		{func(r *http.Request) { r.SetBasicAuth("admin", "wrong") }, 401},
		{func(r *http.Request) { r.SetBasicAuth("user", adminPassword) }, 401},
		{func(r *http.Request) { r.Method = "GET" }, 405},
		{func(r *http.Request) { r.Header.Del("X-Monitor") }, 403},
		{func(r *http.Request) { r.Header.Add("X-Monitor", "1") }, 403},
		{func(r *http.Request) { r.Header.Set("Origin", "https://other.example") }, 403},
		{func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") }, 403},
		{func(r *http.Request) { r.Header.Set("Content-Type", "text/plain") }, 415},
	} {
		r := pairingPost(openPairing)
		tc.mutate(r)
		w := request(h, r)
		if w.Code != tc.want || !json.Valid(w.Body.Bytes()) || w.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("guard returned %d, want %d with uncached JSON", w.Code, tc.want)
		}
	}
	for _, tc := range []struct {
		body string
		want int
	}{
		{strings.Repeat("x", 1025), 413},
		{openPairing + "{}", 400},
		{`{"operation":"open","revision":2}`, 400},
		{`{"operation":"open","name":"win-1","revision":2,"revision":2}`, 400},
		{`{"operation":"open","name":"win-1","revision":2,"code":"01234567"}`, 400},
		{`{"operation":"open","name":"unknown","revision":2}`, 409},
		{`{"operation":"open","name":"win-1","revision":1}`, 409},
	} {
		w := request(h, pairingPost(tc.body))
		if w.Code != tc.want || strings.Contains(w.Body.String(), "01234567") {
			t.Errorf("unsafe rejection or unexpected status %d, want %d", w.Code, tc.want)
		}
	}
	if hub.View() != (pairing.View{}) || len(readServerState(t, h, "01234567").Logs) != 1 {
		t.Fatal("rejected requests changed state")
	}
}

func TestPairingAPILifecycle(t *testing.T) {
	h, hub := pairingDashboard(t)
	post := func(body string, want int) {
		t.Helper()
		w := request(h, pairingPost(body))
		if w.Code != want || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Content-Disposition") != "" ||
			!json.Valid(w.Body.Bytes()) || want == 200 && strings.TrimSpace(w.Body.String()) != "{}" {
			t.Fatalf("unexpected pairing response %d, want %d and no credentials", w.Code, want)
		}
	}
	post(openPairing, 200)
	p := pairingState(t, h)
	if p == nil || p.Name != "win-1" || p.ID == "" || p.Revision != 2 || !p.Expires.After(time.Now()) || p.Code != "" || p.Peer != "" {
		t.Fatal("missing or unexpected pending pairing fields")
	}
	target, err := pairing.Parse(p.Address)
	if err != nil || target.Name != p.Name || target.Server != "192.0.2.10:9443" {
		t.Fatal("pairing address not usable by the installer")
	}
	readServerState(t, h, "key.pem", "cert.pem")
	if w := request(h, httptest.NewRequest("GET", serverOrigin+"/api/state", nil)); w.Code != 401 || strings.Contains(w.Body.String(), p.ID) {
		t.Fatal("unauthenticated dashboard exposed a pending pairing")
	}
	for _, password := range []string{"", adminPassword} {
		cfg, err := control.Open("", nil, "", true)
		if err != nil {
			t.Fatal(err)
		}
		demo := HandlerWithLearning(nil, cfg, new(Logs), "", password, slog.Default(), Learning{Pairing: hub}, "")
		if w := request(demo, pairingPost(openPairing)); w.Code != 404 || pairingState(t, demo) != nil {
			t.Fatal("demo exposed the live pairing hub")
		}
	}
	cancel := `{"operation":"cancel","name":"win-1","revision":2,"id":"` + p.ID + `"}`
	post(openPairing, 409)
	post(strings.Replace(cancel, "cancel", "confirm", 1), 409)
	post(strings.Replace(cancel, p.ID, "01234567", 1), 409)
	if hub.View().ID != p.ID {
		t.Fatal("stale or premature approval changed the invitation")
	}
	post(cancel, 200)
	post(openPairing, 200)
	post(cancel, 409)
	next := pairingState(t, h)
	if next == nil || next.ID == "" || next.ID == p.ID || next.Address == p.Address {
		t.Fatal("previous approval could affect another invitation")
	}
	post(strings.Replace(cancel, p.ID, next.ID, 1), 200)
	if v := pairingState(t, h); v == nil || *v != (pairing.View{}) {
		t.Fatal("cancelled pairing retained in dashboard")
	}
	state := readServerState(t, h, p.ID, p.Address, next.ID, next.Address, "01234567")
	if state.Config.Revision != 2 || len(state.Hosts) != 1 || state.Hosts[0].Enrolled || len(state.Logs) != 5 ||
		state.Logs[1].Operation != "open" || state.Logs[2].Operation != "cancel" {
		t.Fatal("opening or cancelling changed trust or the audit trail")
	}
}
