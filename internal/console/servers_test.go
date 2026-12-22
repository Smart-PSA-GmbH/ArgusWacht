// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package console

import (
	"archive/zip"
	"bytes"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"feuerwache.local/monitor/internal/control"
	"feuerwache.local/monitor/internal/identity"
)

const (
	serverOrigin    = "https://localhost:9000"
	adminPassword   = "test-admin-credential"
	addCollector    = `{"revision":1,"operation":"create","server":{"name":"win-1","platform":"windows","method":"collector","collectors":["native","ipban"],"allow":[]}}`
	enrollCollector = `{"revision":2,"operation":"enroll","server":{"name":"win-1"}}`
)

func serverPost(body string) *http.Request {
	r := httptest.NewRequest("POST", serverOrigin+"/api/servers", strings.NewReader(body))
	r.SetBasicAuth("admin", adminPassword)
	r.Header.Set("X-Monitor", "1")
	r.Header.Set("Origin", serverOrigin)
	r.Header.Set("Sec-Fetch-Site", "same-origin")
	r.Header.Set("Content-Type", "application/json; charset=utf-8")
	return r
}

type dashboardState struct {
	Config control.View
	Hosts  []control.ServerView
	Logs   []struct {
		Host, Operation string
		Revision        int
	}
}

func readServerState(t *testing.T, h http.Handler, forbidden ...string) dashboardState {
	t.Helper()
	r := httptest.NewRequest("GET", serverOrigin+"/api/state", nil)
	r.SetBasicAuth("admin", adminPassword)
	w := request(h, r)
	var state dashboardState
	if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(w.Body.Bytes(), &state) != nil {
		t.Fatal("invalid dashboard state")
	}
	for _, secret := range append(forbidden, adminPassword, "PRIVATE KEY", "ssh_seed", "client_der") {
		if secret == "" || strings.Contains(w.Body.String(), secret) {
			t.Fatal("missing test credential or credential data in dashboard state or logs")
		}
	}
	return state
}

func TestServerAPIGuards(t *testing.T) {
	h, _ := dashboard(t, false, adminPassword, "")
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
		{func(r *http.Request) { r.Header.Set("X-Monitor", "0") }, 403},
		{func(r *http.Request) { r.Header.Set("Origin", "https://localhost:9001") }, 403},
		{func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") }, 403},
		{func(r *http.Request) { r.Header.Set("Content-Type", "text/plain") }, 415},
		{func(r *http.Request) { r.Header.Add("Content-Type", "application/json") }, 415},
	} {
		r := serverPost(addCollector)
		tc.mutate(r)
		w := request(h, r)
		if w.Code != tc.want || !json.Valid(w.Body.Bytes()) || w.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("guard returned %d, want %d with uncached JSON", w.Code, tc.want)
		}
	}
	const secret = "do-not-log-this"
	for _, tc := range []struct {
		body string
		want int
	}{
		{strings.Repeat("x", 64<<10+1), 413},
		{addCollector + "{}", 400},
		{`{"revision":1,"operation":"create","server":null}`, 400},
		{strings.Replace(addCollector, `"revision":1`, `"revision":1,"revision":1`, 1), 400},
		{strings.Replace(addCollector, `"name":`, `"name":"other","name":`, 1), 400},
		{strings.Replace(addCollector, `"allow":[]`, `"allow":[{"user":"a","user":"b"}]`, 1), 400},
		{strings.Replace(addCollector, `"method"`, `"Method"`, 1), 400},
		{strings.Replace(addCollector, `"allow":[]`, `"allow":[],"password":"`+secret+`"`, 1), 400},
		{strings.Replace(addCollector, `"allow":[]`, `"allow":[],"account":"`+secret+`"`, 1), 422},
		{strings.Replace(addCollector, `"allow":[]`, `"allow":null`, 1), 422},
		{enrollCollector, 409},
	} {
		w := request(h, serverPost(tc.body))
		if w.Code != tc.want || !json.Valid(w.Body.Bytes()) || strings.Contains(w.Body.String(), secret) || w.Header().Get("Content-Disposition") != "" {
			t.Errorf("unsafe rejection or unexpected status %d, want %d", w.Code, tc.want)
		}
	}
	state := readServerState(t, h, secret)
	if state.Config.Revision != 1 || len(state.Hosts) != 2 || len(state.Logs) != 0 {
		t.Fatal("rejected API requests changed state")
	}
}

func TestServerAPIEnrollment(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "site")
	if err := identity.Provision(dir, "127.0.0.1", []string{"original"}); err != nil {
		t.Fatal(err)
	}
	ca, err := os.ReadFile(filepath.Join(dir, "server", "ca.pem"))
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := control.Open("", nil, "", false)
	if err != nil {
		t.Fatal(err)
	}
	var logs Logs
	h := Handler(ca, cfg, &logs, "", adminPassword, slog.New(slog.NewJSONHandler(&logs, nil)))
	w := request(h, serverPost(addCollector))
	var view control.View
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &view) != nil || view.Revision != 2 || !slices.Equal(view.Disabled, []string{"win-1"}) {
		t.Fatal("creation should return updated settings with monitoring disabled")
	}
	unauth := serverPost(enrollCollector)
	unauth.Header.Del("Authorization")
	if w := request(h, unauth); w.Code != 401 || w.Header().Get("Content-Disposition") != "" || len(cfg.Certificates()) != 0 {
		t.Fatal("unauthenticated enrollment issued credentials")
	}
	w = request(h, serverPost(enrollCollector))
	hdr := w.Header()
	if w.Code != 200 || hdr.Get("Content-Type") != "application/zip" || hdr.Get("Cache-Control") != "no-store" ||
		hdr.Get("Content-Disposition") != `attachment; filename="identity-win-1.zip"` || hdr.Get("Access-Control-Allow-Origin") != "" {
		t.Fatal("unexpected credential download headers")
	}
	bundle, err := zip.NewReader(bytes.NewReader(w.Body.Bytes()), int64(w.Body.Len()))
	if err != nil {
		t.Fatal(err)
	}
	read := func(name string) []byte {
		t.Helper()
		file, err := bundle.Open("identity/" + name)
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		data, err := io.ReadAll(file)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	key := read("key.pem")
	pair, err := tls.X509KeyPair(read("cert.pem"), key)
	if err != nil || !bytes.Equal(read("ca.pem"), ca) {
		t.Fatal("credential download is not usable with the site CA")
	}
	if _, ok := cfg.Collector("win-1", pair.Certificate[0]); !ok {
		t.Fatal("downloaded certificate is not trusted by the monitor")
	}
	if replay := request(h, serverPost(enrollCollector)); replay.Code != 409 || replay.Header().Get("Content-Disposition") != "" {
		t.Fatal("stale enrollment unexpectedly returned a second bundle")
	}
	block, _ := pem.Decode(key)
	state := readServerState(t, h, base64.StdEncoding.EncodeToString(block.Bytes)[:48], base64.StdEncoding.EncodeToString(pair.Certificate[0]))
	if len(state.Hosts) != 1 || !state.Hosts[0].Managed || !state.Hosts[0].Enrolled || state.Hosts[0].Name != "win-1" ||
		!slices.Contains(state.Hosts[0].Services, "ipban") || state.Config.Revision != 3 || len(state.Logs) != 2 ||
		state.Logs[0].Operation != "create" || state.Logs[1].Operation != "enroll" || state.Logs[1].Host != "win-1" || state.Logs[1].Revision != 3 {
		t.Fatal("state or audit trail does not match the two committed changes")
	}
	w = request(h, serverPost(`{"revision":3,"operation":"remove","server":{"name":"win-1"}}`))
	if w.Code != 200 || len(readServerState(t, h).Hosts) != 0 || len(cfg.Certificates()) != 0 {
		t.Fatal("removal left a host or certificate in the dashboard")
	}
}

func TestServerAPISSHAndDemo(t *testing.T) {
	const addSSH = `{"revision":1,"operation":"create","server":{"name":"ssh-1","method":"ssh","platform":"linux","address":"10.1.2.3","port":22,"account":"reader","allow":[]}}`
	const fingerprint = "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	h, _ := dashboard(t, false, adminPassword, "")
	if request(h, serverPost(addSSH)).Code != 422 {
		t.Fatal("accepted missing host fingerprint outside demo")
	}
	body := strings.Replace(addSSH, `"allow":[]`, `"allow":[],"fingerprint":"`+fingerprint+`"`, 1)
	if request(h, serverPost(body)).Code != 200 {
		t.Fatal("could not register SSH target")
	}
	state := readServerState(t, h)
	if len(state.Hosts) != 3 || state.Hosts[1].Name != "ssh-1" || state.Hosts[1].Fingerprint != fingerprint ||
		!strings.HasPrefix(state.Hosts[1].PublicKey, "ssh-ed25519 ") || !slices.Equal(state.Config.Disabled, []string{"ssh-1"}) {
		t.Fatal("missing SSH public key or initial switch")
	}

	demo, _ := dashboard(t, true, "", "")
	if request(demo, serverPost(addCollector)).Code != 200 || request(demo, serverPost(enrollCollector)).Code != 422 {
		t.Fatal("demo should allow configuration only")
	}
	if request(demo, serverPost(strings.Replace(addSSH, `"revision":1`, `"revision":2`, 1))).Code != 200 {
		t.Fatal("demo requires a live SSH fingerprint")
	}
	state = readServerState(t, demo)
	if !state.Config.Demo || state.Config.Revision != 3 || len(state.Hosts) != 4 {
		t.Fatal("demo changes missing")
	}
	for _, host := range state.Hosts {
		if host.Enrolled || host.PublicKey != "" {
			t.Fatal("demo exposed working access credentials")
		}
	}
}

func TestPasswordAPIRedactionAndGuards(t *testing.T) {
	h, _ := dashboard(t, false, adminPassword, "")
	const password = "ssh-write-only-example"
	const body = `{"revision":1,"operation":"create","password":"` + password + `","server":{"name":"linux-pw","platform":"linux","method":"ssh","ssh_auth":"password","account":"reader","address":"10.2.3.4","port":22,"detection":"adaptive"}}`
	for _, change := range []string{strings.Replace(body, "linux-pw", "bad/name", 1), strings.Replace(body, "reader", "root", 1), strings.Replace(body, `"ssh_auth":"password",`, "", 1)} {
		w := request(h, serverPost(change))
		if w.Code != 422 || strings.Contains(w.Body.String(), password) {
			t.Fatal("bad password change accepted or leaked")
		}
	}
	w := request(h, serverPost(body))
	if w.Code != 200 || strings.Contains(w.Body.String(), password) {
		t.Fatal("password submission failed or leaked")
	}
	view := readServerState(t, h, password, "ssh_password_box")
	if v := view.Hosts[1]; !v.PasswordSet || v.Fingerprint != "" || v.PublicKey != "" {
		t.Fatal("unexpected password state")
	}
	const identify = `{"revision":2,"operation":"identify","server":{"name":"linux-pw"}}`
	r := serverPost(identify)
	r.Header.Set("Origin", "https://different.example")
	if request(h, r).Code != 403 {
		t.Fatal("cross-origin identify accepted")
	}
	r = serverPost(identify)
	r.Header.Del("Authorization")
	if request(h, r).Code != 401 {
		t.Fatal("unauthenticated identify accepted")
	}
	w = request(h, serverPost(`{"revision":2,"operation":"pin","server":{"name":"linux-pw","fingerprint":"SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"}}`))
	if w.Code != 200 {
		t.Fatal(w.Code)
	}
	view = readServerState(t, h, password, "ssh_password_box")
	if view.Hosts[1].Fingerprint == "" || !slices.Contains(view.Config.Disabled, "linux-pw") {
		t.Fatal("missing confirmation or unexpected activation")
	}
}
