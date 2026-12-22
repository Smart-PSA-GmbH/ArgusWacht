// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"feuerwache.local/monitor/internal/identity"
)

func TestDemo(t *testing.T) {
	var output bytes.Buffer

	if err := run(context.Background(), []string{"demo"}, &output); err != nil {
		t.Fatal(err)
	}
	s := output.String()
	if !strings.Contains(s, "Ungewöhnliche Ereignisfolge") || !strings.Contains(s, "IP-Sperre") || strings.Count(s, `"type":"IT-Sicherheitsalarm"`) != 2 || strings.Count(s, `"type":"IT-Sicherheitswarnung"`) != 3 || !strings.Contains(s, `"reason":"repeated_login_failures"`) || !strings.Contains(s, `"reason":"account_not_allowed"`) || !strings.Contains(s, `"reason":"source_not_allowed"`) || strings.Count(s, `"previous_failures":1`) != 2 {
		t.Fatal(s)
	}
	if err := run(context.Background(), []string{"demo", "-send"}, &output); err == nil {
		t.Fatal("demo must not allow sending")
	}
}

func TestLANAdministrationTLS(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "keys")
	const addr = "10.40.0.10"
	if err := identity.Provision(dir, addr, []string{"node"}); err != nil {
		t.Fatal(err)
	}
	ingress, err := identity.Server(filepath.Join(dir, "server"))
	if err != nil {
		t.Fatal(err)
	}
	for _, ip := range []string{"0.0.0.0", "", "127.0.0.1", "10.40.0.11", "192.0.2.1"} {
		if _, err := lanTLS(ip, ingress); err == nil {
			t.Fatalf("invalid bind address %s", ip)
		}
	}
	web, err := lanTLS(addr, ingress)
	if err != nil {
		t.Fatal(err)
	}
	if web.ClientAuth != tls.NoClientCert || ingress.ClientAuth != tls.RequireAndVerifyClientCert || web.MinVersion != tls.VersionTLS13 {
		t.Fatal("listener configurations must stay separate")
	}
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) }))
	server.TLS = web
	server.StartTLS()
	defer server.Close()
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{ServerName: addr, RootCAs: ingress.ClientCAs, MinVersion: tls.VersionTLS13}}, Timeout: 3 * time.Second}
	defer client.CloseIdleConnections()
	res, err := client.Get(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != 204 {
		t.Fatal(res.Status)
	}
}
