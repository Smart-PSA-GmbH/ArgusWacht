// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package link

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"feuerwache.local/monitor/internal/event"
	"feuerwache.local/monitor/internal/identity"
	"feuerwache.local/monitor/internal/policy"
)

func TestPlanUsesVerifiedHostAndSwitches(t *testing.T) {
	cfg := registry(t, policy.Hosts{
		"gateway": {Name: "gateway", Platform: "linux", Collectors: []string{"native", "docker", "mqtt"}},
		"other":   {Name: "other", Platform: "linux", Collectors: []string{"kubernetes"}},
	})
	handler, _ := Handler(t.Context(), cfg, nil, slog.New(slog.DiscardHandler), "")
	check := func(alias, platform string, code int, want ...string) {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/v1/"+platform+"/sources?host=other", nil)
		if alias != "" {
			cert := &x509.Certificate{Subject: pkix.Name{CommonName: alias}, Raw: []byte("test")}
			req.TLS = &tls.ConnectionState{VerifiedChains: [][]*x509.Certificate{{cert}}}
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != code {
			t.Fatalf("status %d", rec.Code)
		}
		var ids []string
		if code == http.StatusOK && (json.Unmarshal(rec.Body.Bytes(), &ids) != nil || ids == nil || !slices.Equal(ids, want)) {
			t.Fatalf("unexpected inputs: %s", rec.Body.String())
		}
	}
	check("", "linux", 403)
	check("gateway", "windows", 403)
	check("unregistered", "linux", 403)
	check("gateway", "linux", 200, "native", "docker", "mqtt")
	setDisabled(t, cfg, "gateway/ssh", "gateway/mqtt")
	check("gateway", "linux", 200, "docker")
	setDisabled(t, cfg, "gateway")
	check("gateway", "linux", 200)
}

func TestUnavailableIsNotAHealthyHeartbeat(t *testing.T) {
	cfg := registry(t, policy.Hosts{"gw": {Name: "gw", Platform: "linux", Collectors: []string{"native", "docker"}}})
	now := time.Now()
	readers := map[origin]activity{
		{"gw", "native"}: {seen: now},
		{"gw", "docker"}: {seen: now, failed: true},
	}
	host := snapshot(cfg, readers, now).Hosts["gw"]
	if host.Status != "partial" || host.Sources["docker"].Status != "error" || host.Sources["native"].Status != "online" {
		t.Fatalf("wrong health: %+v", host)
	}
	if snapshot(cfg, readers, now.Add(lostAfter)).Hosts["gw"].Sources["docker"].Status != "offline" {
		t.Fatal("dead reader still reported as connected")
	}
}

func TestWebPlanAndCheckpointsOverMTLS(t *testing.T) {
	ctx := t.Context()
	cfg := registry(t, policy.Hosts{"web": {Name: "web", Platform: "linux", Collectors: []string{"native", "nginx", "apache"}}})
	log := slog.New(slog.DiscardHandler)
	var accepted atomic.Int32
	rec := event.Record{ID: "event1", Time: time.Now().UTC(), Service: "nginx", Action: "web_request", Scope: "portal", Count: 9}
	handler, _ := Handler(ctx, cfg, func(_ context.Context, host string, got event.Record) error {
		if host != "web" || got != rec {
			t.Errorf("unexpected event %+v", got)
		}
		accepted.Add(1)
		return nil
	}, log, "")
	s := httptest.NewUnstartedServer(handler)
	defer s.Close()
	keys := filepath.Join(t.TempDir(), "keys")
	if err := identity.Provision(keys, s.Listener.Addr().(*net.TCPAddr).IP.String(), []string{"web"}); err != nil {
		t.Fatal(err)
	}
	var err error
	s.TLS, err = identity.Server(filepath.Join(keys, "server"))
	if err != nil {
		t.Fatal(err)
	}
	s.StartTLS()
	cert, err := identity.Client(filepath.Join(keys, "clients", "web"))
	if err != nil {
		t.Fatal(err)
	}
	client, err := NewClient(s.Listener.Addr().String(), "linux", "nginx", cert)
	if err != nil {
		t.Fatal(err)
	}
	defer client.http.CloseIdleConnections()
	initial, err := client.Sources(ctx)
	if err != nil || len(initial) != 3 || initial["nginx"] < 1 || initial["apache"] < 1 || initial["native"] != 0 {
		t.Fatal(initial, err)
	}
	client.webStart = initial["nginx"]
	bad := rec
	bad.User = "must-not-be-transmitted"
	if _, err := client.post(ctx, &bad); err == nil || strings.Contains(err.Error(), "HTTP") {
		t.Fatal("collector transmitted account data")
	}
	body, _ := json.Marshal(bad)
	if _, err := client.postJSON(ctx, "event", body); err == nil || !strings.Contains(err.Error(), "HTTP 422") || accepted.Load() != 0 {
		t.Fatal("web endpoint accepted account data")
	}
	path := filepath.Join(t.TempDir(), "web.cursor")
	step := func(want, next string, e *event.Record) {
		t.Helper()
		if err := client.collect(ctx, path, func(_ context.Context, cursor string, emit func(string, *event.Record) error) error {
			if cursor != want {
				t.Fatalf("resume cursor %q, want %q", cursor, want)
			}
			return emit(next, e)
		}, log, time.Minute); err != nil {
			t.Fatal(err)
		}
	}
	step("", "initial", nil)
	step("initial", "committed", &rec)
	if data, err := os.ReadFile(path); err != nil || string(data) != "1/committed" || accepted.Load() != 1 {
		t.Fatal("checkpoint must only store revision and position", err)
	}
	setDisabled(t, cfg, "web/nginx")
	if _, err := client.post(ctx, &rec); err == nil {
		t.Fatal("disabled web events were accepted")
	}
	setDisabled(t, cfg)
	if _, err := client.post(ctx, &rec); err == nil || accepted.Load() != 1 {
		t.Fatal("old activation remained valid")
	}
	current, err := client.Sources(ctx)
	if err != nil || current["nginx"] <= initial["nginx"] || current["apache"] != initial["apache"] {
		t.Fatal(current, err)
	}
	client.webStart = current["nginx"]
	step("", "fresh", nil)
}

func TestCountOnlyOnWebProtocol(t *testing.T) {
	for _, invalid := range []string{
		`{"service":"ssh","success":false,"count":0}`,
		`{"service":"nginx","success":false}`,
		`{"service":"apache","success":false,"count":1,"count":2}`,
		`{"service":"nginx","success":false,"count":1,"url":"/sensitive"}`,
	} {
		if _, ok := decodeEvent(strings.NewReader(invalid)); ok {
			t.Fatalf("accepted %s", invalid)
		}
	}
}
