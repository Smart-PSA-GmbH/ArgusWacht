// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package console

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"feuerwache.local/monitor/internal/behavior"
	"feuerwache.local/monitor/internal/control"
	"feuerwache.local/monitor/internal/localai"
)

func TestSiteModelAPI(t *testing.T) {
	m, err := localai.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	store, err := behavior.Open("")
	if err != nil {
		t.Fatal(err)
	}
	handler := func(ai *localai.Manager, demo bool) http.Handler {
		t.Helper()
		cfg, err := control.Open("", nil, "", demo)
		if err != nil {
			t.Fatal(err)
		}
		return HandlerWithLearning(nil, cfg, new(Logs), "", adminPassword, slog.Default(), Learning{Store: store, AI: ai}, "")
	}
	req := func(body string) *http.Request {
		r := serverPost(body)
		r.URL.Path = "/api/learning/ai"
		if body == "" {
			r.Method = http.MethodGet
		}
		return r
	}
	h := handler(m, false)
	start := m.Status()
	body := `{"action":"disable","version":"` + start.Version + `"}`
	for _, tc := range []struct {
		body   string
		mutate func(*http.Request)
		want   int
	}{
		{"", func(r *http.Request) { r.Header.Del("Authorization") }, 401},
		{"", func(r *http.Request) { r.Header.Del("X-Monitor") }, 403},
		{body, func(r *http.Request) { r.Header.Add("X-Monitor", "1") }, 403},
		{body, func(r *http.Request) { r.Header.Set("Origin", "https://other.invalid") }, 403},
		{body, func(r *http.Request) { r.Header.Set("Content-Type", "text/plain") }, 415},
		{body, func(r *http.Request) { r.Method = http.MethodDelete }, 405},
		{strings.Repeat("x", 1025), nil, 413},
		{`{"action":"train"}`, nil, 400},
		{`{"action":"train","version":null}`, nil, 400},
		{`{"action":"train","version":"a","version":"b"}`, nil, 400},
		{`{"Action":"train","version":"b"}`, nil, 400},
		{`{"action":"train","version":"b","path":"x"}`, nil, 400},
		{`{"action":"unknown","version":"b"}`, nil, 400},
		{`{"action":"disable","version":"old"}`, nil, 409},
		{strings.Replace(body, "disable", "activate", 1), nil, 409},
	} {
		r := req(tc.body)
		if tc.mutate != nil {
			tc.mutate(r)
		}
		if w := request(h, r); w.Code != tc.want || m.Status().Version != start.Version {
			t.Fatalf("want %d without mutation, got %d %s", tc.want, w.Code, w.Body)
		}
	}
	for _, fixed := range []http.Handler{handler(nil, false), handler(m, true)} {
		if w := request(fixed, req("")); w.Code != 200 || strings.TrimSpace(w.Body.String()) != `{"mode":"fixed"}` {
			t.Fatal(w.Code, w.Body)
		}
		if w := request(fixed, req(body)); w.Code != 403 || m.Status().Version != start.Version {
			t.Fatal(w.Code, w.Body)
		}
	}
	r := req("")
	r.URL.Path = "/api/learning"
	var learning behavior.View
	if w := request(h, r); w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &learning) != nil || learning.Model != m.Name() {
		t.Fatal(w.Code, w.Body)
	}
	status := func(body string) localai.Status {
		t.Helper()
		var s localai.Status
		w := request(h, req(body))
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &s) != nil || s.Version == "" || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal(w.Code, w.Body)
		}
		return s
	}
	if s := status(""); s.Mode != "collecting" || s.Version != start.Version {
		t.Fatal(s)
	}
	paused := status(body)
	if paused.Mode != "disabled" || paused.Version == start.Version || request(h, req(body)).Code != 409 {
		t.Fatal(paused)
	}
	if s := status(`{"action":"enable","version":"` + paused.Version + `"}`); s.Mode != "collecting" {
		t.Fatal(s)
	}
}
