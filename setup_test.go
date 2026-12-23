// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package main

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"feuerwache.local/monitor/internal/identity"
)

func setupRequest(t *testing.T, w setupWizard, h http.Handler, password string, values map[string]string, zip []byte, change func(*http.Request)) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest("GET", w.origin()+"/api/setup", nil)
	if values != nil {
		info := setupRequest(t, w, h, password, nil, nil, nil)
		var cfg struct{ CSRF string }
		if err := json.Unmarshal(info.Body.Bytes(), &cfg); err != nil || len(cfg.CSRF) < 16 {
			t.Fatal("setup unavailable")
		}
		var body bytes.Buffer
		writer := multipart.NewWriter(&body)
		for key, val := range values {
			if err := writer.WriteField(key, val); err != nil {
				t.Fatal(err)
			}
		}
		if zip != nil {
			f, err := writer.CreateFormFile("identity", "identity.zip")
			if err != nil {
				t.Fatal(err)
			}
			f.Write(zip)
		}
		writer.Close()
		r = httptest.NewRequest("POST", w.origin()+"/api/setup", &body)
		r.Header.Set("Content-Type", writer.FormDataContentType())
		r.Header.Set("X-Argus-Setup", cfg.CSRF)
		r.Header.Set("Origin", w.origin())
	}
	r.SetBasicAuth("admin", password)
	if change != nil {
		change(r)
	}
	out := httptest.NewRecorder()
	h.ServeHTTP(out, r)
	if out.Header().Get("Cache-Control") != "no-store" || strings.Contains(out.Body.String(), password) {
		t.Fatal("cache or credential exposure")
	}
	return out
}

func TestFirstRunContainerAndRestart(t *testing.T) {
	w := setupWizard{dir: t.TempDir(), platform: "linux", ip: "192.168.10.8", web: 8788}
	wantRole := func(expected string) {
		t.Helper()
		role, err := dockerRole(w.dir, w.ip, "")
		if err != nil || role != expected {
			t.Fatalf("got %s, %v", role, err)
		}
	}
	wantRole("setup")
	password, err := w.prepare()
	if err != nil {
		t.Fatal(err)
	}
	wantRole("setup")
	again, err := w.prepare()
	if err != nil || password != again {
		t.Fatal("setup login changed on restart", err)
	}
	saved := make(chan struct{})
	handler := w.handler(password, saved)
	form := map[string]string{"role": "server", "server": w.ip}
	for _, guard := range []struct {
		change func(*http.Request)
		code   int
	}{
		{func(r *http.Request) { r.SetBasicAuth("admin", "incorrect") }, 401},
		{func(r *http.Request) { r.TLS = nil }, 403},
		{func(r *http.Request) { r.Host = "other.local" }, 403},
		{func(r *http.Request) { r.Header.Del("X-Argus-Setup") }, 403},
		{func(r *http.Request) { r.Header.Set("Origin", "https://foreign.invalid") }, 403},
		{func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") }, 403},
	} {
		if got := setupRequest(t, w, handler, password, form, nil, guard.change); got.Code != guard.code {
			t.Fatalf("guard status %d want %d", got.Code, guard.code)
		}
	}
	if got := setupRequest(t, w, handler, password, map[string]string{"role": "server", "server": "10.12.0.1"}, nil, nil); got.Code != 400 {
		t.Fatal("accepted wrong Docker address")
	}
	wantRole("setup")
	var wg sync.WaitGroup
	results := make(chan int, 2)
	for range 2 {
		wg.Go(func() { results <- setupRequest(t, w, handler, password, form, nil, nil).Code })
	}
	wg.Wait()
	a, b := <-results, <-results
	if !(a == 200 && b == 409 || b == 200 && a == 409) {
		t.Fatalf("expected exactly one initialization: %d %d", a, b)
	}
	select {
	case <-saved:
	default:
		t.Fatal("no restart signal")
	}
	wantRole("server")
	if _, err := w.prepare(); err == nil {
		t.Fatal("setup reopened")
	}
	if _, err := dockerRole(w.dir, w.ip, "client"); err == nil {
		t.Fatal("accepted role change")
	}
	if _, err := dockerRole(w.dir, "192.168.10.9", ""); err == nil {
		t.Fatal("accepted IP change")
	}
	after, err := initializeContainer(w.dir, w.ip)
	if err != nil || after != password {
		t.Fatal("admin login did not survive", err)
	}
}

func TestFirstRunClient(t *testing.T) {
	w := setupWizard{dir: t.TempDir(), platform: "linux", web: 8787}
	pass, err := w.prepare()
	if err != nil {
		t.Fatal(err)
	}
	handler := w.handler(pass, make(chan struct{}))
	values := map[string]string{"role": "client", "server": "zentrale.wache.example", "sources": "docker,nginx"}
	for _, zip := range [][]byte{nil, []byte("malformed"), make([]byte, identity.MaxClientZIP+1), make([]byte, 2*identity.MaxClientZIP)} {
		got := setupRequest(t, w, handler, pass, values, zip, nil)
		if got.Code != 400 || exists(filepath.Join(w.dir, "installation.json")) {
			t.Fatal("invalid ZIP accepted", got.Code)
		}
	}
	caDir := filepath.Join(t.TempDir(), "private")
	if err := identity.Provision(caDir, "zentrale.wache.example", nil); err != nil {
		t.Fatal(err)
	}
	ca, err := os.ReadFile(filepath.Join(caDir, "server", "ca.pem"))
	if err != nil {
		t.Fatal(err)
	}
	zip, _, err := identity.Enroll(ca, "wache-3")
	if err != nil {
		t.Fatal(err)
	}
	values["sources"] = "native,unknown"
	if got := setupRequest(t, w, handler, pass, values, zip, nil); got.Code != 400 {
		t.Fatal("unknown source")
	}
	values["sources"] = "native,docker"
	if got := setupRequest(t, w, handler, pass, values, zip, nil); got.Code != 200 {
		t.Fatal(got.Body.String())
	}
	c, err := loadInstallation(w.dir, "linux")
	if err != nil || c.Role != "client" || c.Server != "zentrale.wache.example:9443" || c.Sources != "native,docker" || c.Web != 0 {
		t.Fatal(c, err)
	}
	if _, err := identity.Client(filepath.Join(w.dir, "private", "identity")); err != nil {
		t.Fatal(err)
	}
	if exists(filepath.Join(w.dir, "private", "admin-password.txt")) {
		t.Fatal("setup password retained")
	}
	if _, err := w.prepare(); err == nil {
		t.Fatal("client setup reopened")
	}
}

func TestLegacyContainerAndInterruptedSetup(t *testing.T) {
	const ip = "10.0.2.3"
	dir := t.TempDir()
	if mode, err := dockerRole(dir, ip, "server"); err != nil || mode != "server" {
		t.Fatal(mode, err)
	}
	if _, err := initializeContainer(dir, ip); err != nil {
		t.Fatal(err)
	}
	if mode, err := dockerRole(dir, ip, ""); err != nil || mode != "server" {
		t.Fatal(mode, err)
	}
	if _, err := dockerRole(dir, ip, "client"); err == nil {
		t.Fatal("legacy role change")
	}
	if err := os.WriteFile(filepath.Join(dir, "installation.json"), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := dockerRole(dir, ip, ""); err == nil {
		t.Fatal("ignored corrupt configuration")
	}
	w := setupWizard{dir: t.TempDir(), platform: "linux", web: 8788, ip: ip, requested: "client"}
	pass, err := w.prepare()
	if err != nil {
		t.Fatal(err)
	}
	conf := setupRequest(t, w, w.handler(pass, make(chan struct{})), pass, nil, nil, nil)
	if !strings.Contains(conf.Body.String(), `"role":"client"`) {
		t.Fatal("missing preset")
	}
	if err := w.save(installation{Role: "server", Server: ip}, nil); err == nil {
		t.Fatal("ignored preset")
	}
	if err := w.validate(&installation{Role: "client", Server: ip, Sources: "native"}, []byte("x")); err == nil {
		t.Fatal("native source in Docker")
	}
	if err := os.Mkdir(filepath.Join(w.dir, "private", ".applying"), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := w.prepare(); err == nil {
		t.Fatal("ignored interrupted installation")
	}
}
