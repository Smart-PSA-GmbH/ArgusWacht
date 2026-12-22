// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package link

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"feuerwache.local/monitor/internal/control"
	"feuerwache.local/monitor/internal/event"
	"feuerwache.local/monitor/internal/identity"
	"feuerwache.local/monitor/internal/policy"
)

func registry(t *testing.T, hosts policy.Hosts) *control.Control {
	t.Helper()
	c, err := control.Open("", hosts, "", false)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func setDisabled(t *testing.T, c *control.Control, keys ...string) {
	t.Helper()
	if err := c.Update(control.Patch{Revision: c.View().Revision, Disabled: &keys}); err != nil {
		t.Fatal(err)
	}
}

func TestCollectOverMutualTLS(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	root := t.TempDir()
	keys, path := filepath.Join(root, "tls"), filepath.Join(root, "state", "cursor")
	hosts := policy.Hosts{
		"web":     {Name: "web", Platform: "linux", Collectors: []string{"native", "json"}, Applications: []string{"php"}},
		"windows": {Name: "windows", Platform: "windows"},
	}
	status := filepath.Join(root, "state", "status.json")
	login := event.Record{ID: "1", Time: time.Now().UTC(), Service: "ssh", User: "ops", IP: "192.0.2.9", Success: true}
	var calls atomic.Int32
	process := func(_ context.Context, host string, got event.Record) error {
		calls.Add(1)
		if host != "web" || got != login {
			t.Errorf("unexpected login from %q: %+v", host, got)
		}
		if raw, err := os.ReadFile(path); err != nil || string(raw) != "initial" {
			t.Errorf("cursor before acknowledgement: %q, %v", raw, err)
		}
		return nil
	}
	handler, _ := Handler(ctx, registry(t, hosts), process, log, status)
	s := httptest.NewUnstartedServer(handler)
	defer s.Close()
	s.Config.ErrorLog = slog.NewLogLogger(log.Handler(), slog.LevelWarn)
	if err := identity.Provision(keys, s.Listener.Addr().(*net.TCPAddr).IP.String(), []string{"web"}); err != nil {
		t.Fatal(err)
	}
	var err error
	s.TLS, err = identity.Server(filepath.Join(keys, "server"))
	if err != nil {
		t.Fatal(err)
	}
	s.StartTLS()
	cfg, err := identity.Client(filepath.Join(keys, "clients", "web"))
	if err != nil {
		t.Fatal(err)
	}

	// Malformed events must be rejected before processing, even over valid mTLS.
	raw := &http.Client{Transport: &http.Transport{TLSClientConfig: cfg}, Timeout: 2 * time.Second}
	defer raw.CloseIdleConnections()
	const base = `{"id":"1","time":"2026-01-01T00:00:00Z","service":"ssh","user":"ops"`
	for _, suffix := range []string{
		`}`, `,"success":null}`, `,"success":"true"}`, `,"Success":true}`,
		`,"success":true,"success":false}`, `,"success":true,"SUCCESS":false}`,
		`,"success":true,"su\u0063cess":false}`, `,"success":true,"user":"other"}`,
		`,"success":true,"ID":"2"}`, `,"success":true,"host":"windows"}`,
		`,"success":true}{}`, `,"success":true}` + strings.Repeat(" ", 8192),
	} {
		resp, err := raw.Post(s.URL+"/v1/linux/native/event", "application/json", strings.NewReader(base+suffix))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest || calls.Load() != 0 {
			t.Fatalf("malformed event %q: HTTP %d, processed %d", strings.TrimSpace(suffix), resp.StatusCode, calls.Load())
		}
	}

	for _, tc := range []struct {
		platform, source, resume, next, status string
		event                                  event.Record
	}{
		{"linux", "native", "", "acked", "", login},
		{"linux", "native", "acked", "invalid", "HTTP 422", event.Record{Service: "ssh", Time: login.Time}},
		{"linux", "fail2ban", "acked", "wrong-source", "HTTP 403", login},
		{"linux", "native", "acked", "wrong-provenance", "HTTP 422", event.Record{ID: "2", Time: login.Time, Service: "php", Action: "login"}},
		{"windows", "native", "acked", "wrong-platform", "HTTP 403", login},
	} {
		client, err := NewClient(s.Listener.Addr().String(), tc.platform, tc.source, cfg)
		if err != nil {
			t.Fatal(err)
		}
		client.serviceProbe = nil
		err = client.Collect(ctx, path, func(_ context.Context, cursor string, emit func(string, *event.Record) error) error {
			if cursor != tc.resume {
				t.Fatalf("resume cursor %q, want %q", cursor, tc.resume)
			}
			if cursor == "" {
				if err := emit("initial", nil); err != nil {
					return err
				}
			}
			return emit(tc.next, &tc.event)
		}, log)
		if (err == nil) != (tc.status == "") || (err != nil && !strings.Contains(err.Error(), tc.status)) {
			t.Fatalf("%s: got %v, want %q", tc.next, err, tc.status)
		}
		if raw, err := os.ReadFile(path); err != nil || string(raw) != "acked" || calls.Load() != 1 {
			t.Fatalf("%s: cursor %q (%v), processed %d logins", tc.next, raw, err, calls.Load())
		}
	}

	deadline := time.Now().Add(2 * time.Second)
	for {
		data, err := os.ReadFile(status)
		var got inventory
		if err != nil || json.Unmarshal(data, &got) != nil || got.UpdatedAt.IsZero() {
			t.Fatalf("status %q (%v)", data, err)
		}
		web := got.Hosts["web"]
		if web.Sources["native"].Status == "online" {
			if web.Sources["native"].LastSeen == nil || web.Status != "partial" || web.Sources["json"].Status != "waiting" || got.Hosts["windows"].Status != "waiting" || len(web.Sources) != 2 {
				t.Fatalf("unexpected status %s", data)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("status update missing %s", data)
		}
		time.Sleep(time.Millisecond * 10)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(status)
		if err != nil || info.Mode().Perm()&0077 != 0 {
			t.Fatalf("insecure status permissions %v %v", info, err)
		}
	}
}

func TestInventoryStates(t *testing.T) {
	cfg := registry(t, policy.Hosts{"web": {Name: "web", Platform: "linux", Collectors: []string{"native", "json"}, Applications: []string{"php"}}})
	now := time.Now()
	active := map[origin]activity{}
	check := func(host, native, js string) {
		t.Helper()
		current := snapshot(cfg, active, now).Hosts["web"]
		if current.Status != host || current.Sources["native"].Status != native || current.Sources["json"].Status != js {
			t.Fatalf("expected %s/%s/%s, got %+v", host, native, js, current)
		}
	}
	check("waiting", "waiting", "waiting")
	now = now.Add(90 * time.Second)
	check("missing", "missing", "missing")
	active[origin{"web", "native"}] = activity{enabledAt: now, seen: now}
	check("partial", "online", "missing")
	active[origin{"web", "json"}] = activity{enabledAt: now, seen: now}
	check("online", "online", "online")
	now = now.Add(90 * time.Second)
	check("offline", "offline", "offline")
	active[origin{"web", "json"}] = activity{enabledAt: now, seen: now}
	check("partial", "offline", "online")
	setDisabled(t, cfg, "web/ssh")
	check("online", "disabled", "online")
	setDisabled(t, cfg, "web")
	check("disabled", "disabled", "disabled")
	if len(active) != 0 {
		t.Fatal("disabled sources retained old heartbeats")
	}
	now = now.Add(time.Hour)
	setDisabled(t, cfg, "web/php")
	check("waiting", "waiting", "disabled")
	now = now.Add(89 * time.Second)
	setDisabled(t, cfg)
	check("waiting", "waiting", "waiting")
	now = now.Add(time.Second)
	check("missing", "missing", "waiting")
	now = now.Add(89 * time.Second)
	check("missing", "missing", "missing")
}

func TestGroupedInputSwitches(t *testing.T) {
	cfg := registry(t, policy.Hosts{"win": {Name: "win", Platform: "windows", Collectors: []string{"native", "json", "mqtt"}, Applications: []string{"php", "mail"}}})
	now := time.Now()
	active := map[origin]activity{}
	setDisabled(t, cfg, "win/rdp", "win/network", "win/php", "win/mqtt")
	h := snapshot(cfg, active, now).Hosts["win"]
	if h.Sources["native"].Status != "waiting" || h.Sources["json"].Status != "waiting" || h.Sources["mqtt"].Status != "disabled" {
		t.Fatalf("expected two enabled sources: %+v", h)
	}
	setDisabled(t, cfg, "win/rdp", "win/network", "win/interactive", "win/php", "win/mail", "win/mqtt")
	h = snapshot(cfg, active, now.Add(time.Hour)).Hosts["win"]
	if h.Status != "disabled" || len(active) != 0 {
		t.Fatalf("disabled services marked missing: %+v", h)
	}
	setDisabled(t, cfg, "win/rdp", "win/network", "win/interactive", "win/php", "win/mail")
	h = snapshot(cfg, active, now.Add(2*time.Hour)).Hosts["win"]
	if h.Status != "waiting" || h.Sources["mqtt"].Status != "waiting" || len(active) != 1 {
		t.Fatalf("MQTT did not get a fresh grace period: %+v", h)
	}
}

func TestTrackUpdatesOnConfigChange(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cfg, err := control.Open("", nil, "", true)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "status.json")
	contact := track(ctx, cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), path)
	wait := func(want string) {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for {
			var got inventory
			data, err := os.ReadFile(path)
			if err != nil || json.Unmarshal(data, &got) != nil {
				t.Fatalf("invalid inventory: %v", err)
			}
			h, exists := got.Hosts["added"]
			if !exists && want == "" {
				return
			}
			if exists && h.Status == want && h.Sources["native"].Status == want {
				if want != "online" && h.Sources["native"].LastSeen != nil {
					t.Fatal("stale heartbeat")
				}
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("want %q, got %s", want, data)
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	update := func(op string) {
		t.Helper()
		s := control.Registration{Host: policy.Host{Name: "added", Platform: "linux", Allow: []policy.Grant{}}, Method: "collector"}
		if _, err := cfg.Configure(control.ServerChange{Revision: cfg.View().Revision, Operation: op, Server: s}, nil); err != nil {
			t.Fatal(err)
		}
	}
	update("create")
	wait("disabled")
	setDisabled(t, cfg)
	wait("waiting")
	contact(origin{"added", "native"}, false)
	wait("online")
	setDisabled(t, cfg, "added")
	wait("disabled")
	contact(origin{"added", "native"}, false)
	setDisabled(t, cfg)
	wait("waiting")
	update("remove")
	wait("")
}

func TestMQTTEventFields(t *testing.T) {
	e := event.Record{ID: "1", Time: time.Now().UTC(), Service: "mqtt", Action: "publish", Scope: strings.Repeat("x/", 256), ClientID: "station", User: "reader", Success: true, Observed: true}
	data, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := decodeEvent(strings.NewReader(string(data))); !ok || got != e {
		t.Fatalf("MQTT fields lost: %+v", got)
	}
	for _, key := range []string{"observed", "client_id"} {
		if _, ok := decodeEvent(strings.NewReader(string(data[:len(data)-1]) + `,"` + key + `":null}`)); ok {
			t.Fatalf("duplicate %q accepted", key)
		}
	}
}

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestCollectStdinStopsHeartbeat(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	client, err := NewClient("localhost:9443", "windows", "ipban", &tls.Config{})
	if err != nil {
		t.Fatal(err)
	}
	heartbeat := make(chan struct{})
	done := make(chan struct{})
	var posted bool
	client.http.Transport = transportFunc(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case "/v1/windows/ipban/heartbeat":
			close(heartbeat)
			<-r.Context().Done()
			close(done)
			return nil, r.Context().Err()
		case "/v1/windows/ipban/event":
			posted = true
		default:
			t.Errorf("wrong endpoint %v", r.URL)
		}
		return &http.Response{StatusCode: 204, Body: http.NoBody}, nil
	})
	err = client.Collect(ctx, "", func(ctx context.Context, cursor string, emit func(string, *event.Record) error) error {
		if cursor != "" {
			t.Fatal("unexpected bookmark")
		}
		select {
		case <-heartbeat:
		case <-ctx.Done():
			return ctx.Err()
		}
		return emit("", &event.Record{ID: "test"})
	}, log)
	if err != nil || !posted || ctx.Err() != nil {
		t.Fatalf("collect %v, posted %v", err, posted)
	}
	select {
	case <-done:
	default:
		t.Fatal("heartbeat still running")
	}
}

func TestClientSources(t *testing.T) {
	for _, source := range []string{"native", "keycloak", "json", "fail2ban", "ipban", "mqtt", "../native", ""} {
		platform := "linux"
		if source == "ipban" {
			platform = "windows"
		}
		_, err := NewClient("localhost:9443", platform, source, &tls.Config{})
		if invalid := source == "" || source == "../native"; invalid != (err != nil) {
			t.Errorf("%q: %v", source, err)
		}
	}
}
