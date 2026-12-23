// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package console

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"feuerwache.local/monitor/internal/control"
	"feuerwache.local/monitor/internal/gpu"
)

func TestGPUSettings(t *testing.T) {
	engine, err := gpu.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer engine.Close()
	handler := func(g *gpu.Engine, demo bool) http.Handler {
		t.Helper()
		cfg, err := control.Open("", nil, "", demo)
		if err != nil {
			t.Fatal(err)
		}
		return HandlerWithLearning(nil, cfg, new(Logs), "", adminPassword, slog.Default(), Learning{Model: "Transformer", GPU: g}, "")
	}
	req := func(body string) *http.Request {
		r := serverPost(body)
		r.URL.Path = "/api/learning/gpu"
		if body == "" {
			r.Method = http.MethodGet
		}
		return r
	}
	h := handler(engine, false)
	start := engine.Status()
	off := `{"enabled":false,"version":"` + start.Version + `"}`
	for _, unavailable := range []http.Handler{handler(nil, false), handler(engine, true)} {
		if w := request(unavailable, req("")); w.Code != 200 || strings.TrimSpace(w.Body.String()) != `{"available":false}` {
			t.Fatal(w.Code, w.Body)
		}
		if w := request(unavailable, req(off)); w.Code != 403 {
			t.Fatal(w.Code, w.Body)
		}
	}
	for _, tc := range []struct {
		body   string
		mutate func(*http.Request)
		want   int
	}{
		{"", func(r *http.Request) { r.Header.Del("Authorization") }, 401},
		{"", func(r *http.Request) { r.Header.Del("X-Monitor") }, 403},
		{off, func(r *http.Request) { r.Header.Add("X-Monitor", "1") }, 403},
		{off, func(r *http.Request) { r.Header.Set("Origin", "https://other.invalid") }, 403},
		{off, func(r *http.Request) { r.Header.Set("Content-Type", "text/plain") }, 415},
		{off, func(r *http.Request) { r.Method = http.MethodPut }, 405},
		{off, func(r *http.Request) { r.URL.RawQuery = "enabled=true" }, 400},
		{strings.Repeat("x", 1025), nil, 413},
		{`{"enabled":false}`, nil, 400},
		{`{"version":"a"}`, nil, 400},
		{`{"enabled":null,"version":"a"}`, nil, 400},
		{`{"enabled":"false","version":"a"}`, nil, 400},
		{`{"enabled":false,"enabled":true,"version":"a"}`, nil, 400},
		{`{"Enabled":false,"version":"a"}`, nil, 400},
		{`{"enabled":false,"version":"a","device":"x"}`, nil, 400},
		{`{"enabled":false,"version":"stale"}`, nil, 409},
	} {
		r := req(tc.body)
		if tc.mutate != nil {
			tc.mutate(r)
		}
		if w := request(h, r); w.Code != tc.want || engine.Status().Version != start.Version {
			t.Fatalf("want %d without mutation, got %d %s", tc.want, w.Code, w.Body)
		}
	}
	// Writing the CPU preference exercises persistence without touching a GPU driver.
	for _, body := range []string{"", off} {
		var s gpu.Status
		w := request(h, req(body))
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &s) != nil || s.Version == "" || s.Enabled ||
			s.Mode != "cpu" || !s.Available || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal(w.Code, w.Body)
		}
	}
}
