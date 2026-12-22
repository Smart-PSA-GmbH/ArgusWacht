// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package link

import (
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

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
