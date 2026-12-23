// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package console

import (
	"bytes"
	"crypto/ed25519"
	"crypto/x509"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"feuerwache.local/monitor/internal/control"
	"feuerwache.local/monitor/internal/identity"
	"feuerwache.local/monitor/internal/updates"
)

func TestClientUpdatesAPI(t *testing.T) {
	state := t.TempDir()
	dir := filepath.Join(state, "updates")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "publisher.pub"), pub, 0600); err != nil {
		t.Fatal(err)
	}
	path := updates.BinaryPath(dir, "windows", "amd64")
	if err = os.WriteFile(path, []byte("windows fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	release, err := updates.SignRelease(path, "windows", "amd64", "v0.1.0-rc.4", 123, priv)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(release)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path+".json", data, 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := control.Open("", nil, "", false)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := identity.NewCollector("keller")
	if err != nil {
		t.Fatal(err)
	}
	if err = cfg.AcceptCollector(1, "keller", "windows", nil, cert.Leaf.Raw); err != nil {
		t.Fatal(err)
	}
	hub := updates.Open(state, cfg)
	var logs Logs
	h := HandlerWithLearning(nil, cfg, &logs, "", adminPassword, slog.New(slog.NewJSONHandler(&logs, nil)), Learning{Updates: hub}, "")
	api := func(body string) *http.Request {
		r := serverPost(body)
		r.URL.Path = "/api/updates"
		if body == "" {
			r.Method = "GET"
		}
		return r
	}
	const approve = `{"operation":"approve","name":"keller","build":123}`
	for _, tc := range []struct {
		body, header string
		want         int
	}{
		{"", "X-Monitor", 403},
		{approve, "X-Monitor", 403},
		{approve, "Authorization", 401},
		{approve, "Content-Type", 415},
		{approve, "", 409},
		{strings.Repeat("x", 1025), "", 413},
		{strings.Replace(approve, `123`, `123,"url":"https://other.invalid"`, 1), "", 400},
		{strings.Replace(approve, `123`, `123,"build":1`, 1), "", 400},
		{strings.Replace(approve, `approve`, `all`, 1), "", 400},
	} {
		r := api(tc.body)
		r.Header.Del(tc.header)
		if w := request(h, r); w.Code != tc.want {
			t.Error("wrong guard", w.Code, tc.want)
		}
	}
	r := api(approve)
	r.Header.Set("Origin", "https://other.invalid")
	if request(h, r).Code != 403 {
		t.Fatal("cross-origin approval")
	}
	unsupported, _ := dashboard(t, false, adminPassword, "")
	demoCfg, _ := control.Open("", nil, "", true)
	demo := HandlerWithLearning(nil, demoCfg, &logs, "", adminPassword, slog.Default(), Learning{Updates: hub}, "")
	if request(unsupported, api("")).Code != 404 || request(demo, api(approve)).Code != 404 {
		t.Fatal("demo or unsupported access")
	}
	check := func(body, status string) {
		t.Helper()
		w := request(h, api(body))
		var v updates.View
		if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(w.Body.Bytes(), &v) != nil || !v.Ready ||
			len(v.Clients) != 1 || v.Clients[0].Name != "keller" || v.Clients[0].Status != status {
			t.Fatal("unexpected dashboard state", status, w.Code)
		}
		for _, private := range []string{"signature", "publisher", "client_der", dir, "windows fixture"} {
			if strings.Contains(w.Body.String(), private) {
				t.Fatal("sensitive update data in console")
			}
		}
	}
	check("", "unknown")
	raw, _ := json.Marshal(updates.Report{Platform: "windows", Arch: "amd64", Version: "v0.1.0-rc.3", Status: "current"})
	report := httptest.NewRequest("POST", "https://localhost/v1/updates/check", bytes.NewReader(raw))
	report.Header.Set("Content-Type", "application/json")
	report.TLS.VerifiedChains = [][]*x509.Certificate{{cert.Leaf}}
	if request(hub, report).Code != 200 {
		t.Fatal("missing report")
	}
	check("", "available")
	check(approve, "pending")
	check(strings.Replace(approve, "approve", "cancel", 1), "available")
	if cfg.Enabled("keller", "") || cfg.View().Revision != 2 {
		t.Fatal("update approval changed monitoring settings")
	}
}
