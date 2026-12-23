// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package link

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"feuerwache.local/monitor/internal/event"
	"feuerwache.local/monitor/internal/policy"
)

type hostRegistry struct {
	reportingRegistry
	instance int
	replace  bool
}

func (r *hostRegistry) Collector(name string, der []byte) (policy.Host, bool) {
	h, ok := r.Registry.Collector(name, der)
	h.Instance = r.instance
	if r.replace {
		r.instance++
		r.replace = false
	}
	return h, ok && string(der) == "fixture"
}

func TestHostReportValidContact(t *testing.T) {
	cfg := registry(t, policy.Hosts{"web": {
		Name: "web", Platform: "linux", Collectors: []string{"native", "docker", "json", "nginx"}, Applications: []string{"php", "java"},
	}})
	reg := &hostRegistry{reportingRegistry: reportingRegistry{Registry: cfg}, instance: 42}
	process := func(context.Context, string, event.Record) error { return nil }
	reports := 0
	start := time.Now()
	handler, sshContact := HandlerWithHost(t.Context(), reg, process, slog.New(slog.DiscardHandler), "", func(name string, instance int, at time.Time) {
		if name != "web" || instance != 42 || at.Before(start) || at.After(time.Now()) {
			t.Errorf("unexpected contact %s/%d at %v", name, instance, at)
		}
		reports++
	})
	check := func(path, body, der string, status int, want bool) {
		t.Helper()
		method := http.MethodPost
		if path == "sources" {
			method = http.MethodGet
		}
		r := httptest.NewRequest(method, "/v1/linux/"+path, strings.NewReader(body))
		if der != "" {
			cert := &x509.Certificate{Subject: pkix.Name{CommonName: "web"}, Raw: []byte(der)}
			r.TLS = &tls.ConnectionState{VerifiedChains: [][]*x509.Certificate{{cert}}}
		}
		w := httptest.NewRecorder()
		reports = 0
		handler.ServeHTTP(w, r)
		if w.Code != status || (reports == 1) != want || reports > 1 {
			t.Fatalf("%s: status=%d reports=%d, want status=%d contact=%v", path, w.Code, reports, status, want)
		}
	}

	const login = `{"id":"1","time":"2026-01-01T00:00:00Z","service":"ssh","action":"login","user":"ops","ip":"192.0.2.9","success":true}`
	check("native/heartbeat", "", "fixture", 204, true)
	check("docker/unavailable", "", "fixture", 204, true)
	check("native/services", `{"names":["ssh.service"]}`, "fixture", 204, true)
	check("native/services", `{"failed":true}`, "fixture", 204, true)
	check("native/event", login, "fixture", 204, true)
	check("sources", "", "fixture", 200, true)

	check("native/heartbeat", "", "", 403, false)
	check("sources", "", "retired", 403, false)
	check("native/unavailable", "invalid", "fixture", 400, false)
	check("native/services", "{}", "fixture", 400, false)
	check("native/event", "{}", "fixture", 400, false)
	check("docker/event", login, "fixture", 422, false)
	check("nginx/heartbeat", "", "fixture", 403, false)
	check("mqtt/heartbeat", "", "fixture", 403, false)
	reg.replace = true
	check("native/event", login, "fixture", 204, false)
	reg.instance = 42
	setDisabled(t, cfg, "web/docker", "web/php")
	check("docker/heartbeat", "", "fixture", 204, false)
	check("json/event", strings.Replace(login, "ssh", "php", 1), "fixture", 204, false)
	check("json/heartbeat", "", "fixture", 204, true)
	setDisabled(t, cfg, "web")
	check("sources", "", "fixture", 200, false)
	check("native/unavailable", "", "fixture", 204, false)
	check("native/event", login, "fixture", 204, false)
	sshContact("web", "native")
	if reports != 0 {
		t.Fatal("source status must not refresh machine reachability")
	}
}
