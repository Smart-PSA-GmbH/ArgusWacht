// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package console

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"feuerwache.local/monitor/internal/behavior"
	"feuerwache.local/monitor/internal/control"
	"feuerwache.local/monitor/internal/event"
	"feuerwache.local/monitor/internal/policy"
)

func TestLearningAPIAndLifecycle(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	cfg, err := control.Open(path, nil, "", false)
	if err != nil {
		t.Fatal(err)
	}
	store, err := behavior.Open(filepath.Join(dir, "behavior.json"))
	if err != nil {
		t.Fatal(err)
	}
	handler := HandlerWithLearning(nil, cfg, new(Logs), "", adminPassword, slog.New(slog.NewJSONHandler(io.Discard, nil)), Learning{Store: store, Model: "demo", Directory: true}, "")
	const endpoint = serverOrigin + "/api/learning"
	get := func() behavior.View {
		t.Helper()
		r := httptest.NewRequest("GET", endpoint, nil)
		r.SetBasicAuth("admin", adminPassword)
		res := request(handler, r)
		var v behavior.View
		if res.Code != 200 || json.Unmarshal(res.Body.Bytes(), &v) != nil || !v.Directory || v.Model != "demo" {
			t.Fatal(res)
		}
		return v
	}
	if request(handler, httptest.NewRequest("GET", endpoint, nil)).Code != 401 {
		t.Fatal("unprotected review data")
	}
	create := strings.Replace(addCollector, `"allow":[]`, `"detection":"adaptive","critical":true,"sensitivity":"high"`, 1)
	if res := request(handler, serverPost(create)); res.Code != 200 {
		t.Fatal(res.Body)
	}
	h, _ := cfg.Host("win-1")
	if !h.Adaptive() || !h.Critical || h.Sensitivity != "high" || h.Instance == 0 {
		t.Fatal(h)
	}
	cfg2, err := control.Open(path, nil, "", false)
	if err != nil {
		t.Fatal(err)
	}
	if saved, _ := cfg2.Host(h.Name); saved.Instance != h.Instance || !saved.Adaptive() {
		t.Fatal(saved)
	}
	store.Assess(h, event.Record{Service: "rdp", Action: "login", User: "review", Device: "desk", IP: "192.0.2.1", Success: true, Time: time.Now()}, policy.UnknownAccount, behavior.Context{})
	v := get()
	if len(v.Profiles) != 1 || v.Hosts[0].Pending != 1 {
		t.Fatal(v)
	}
	id := v.Profiles[0].ID
	body := `{"operation":"approve","ids":["` + id + `"]}`
	for _, tc := range []struct {
		body, origin string
		code         int
	}{
		{body, "https://wrong.example", 403},
		{`{"operation":"approve","operation":"discard","ids":[]}`, serverOrigin, 400},
		{body, serverOrigin, 200},
		{body, serverOrigin, 409},
	} {
		r := serverPost(tc.body)
		r.URL.Path = "/api/learning"
		r.Header.Set("Origin", tc.origin)
		if res := request(handler, r); res.Code != tc.code {
			t.Fatal(res.Code, res.Body)
		}
	}
	if get().Hosts[0].Approved != 1 {
		t.Fatal("approval missing")
	}
	for i, body := range []string{
		`{"revision":2,"operation":"remove","server":{"name":"win-1"}}`,
		strings.Replace(create, `"revision":1`, `"revision":3`, 1),
	} {
		if res := request(handler, serverPost(body)); res.Code != 200 || len(get().Profiles) != 0 {
			t.Fatal(i, res.Body)
		}
	}
	if fresh, _ := cfg.Host("win-1"); fresh.Instance == h.Instance {
		t.Fatal("server ID reused")
	}
}
