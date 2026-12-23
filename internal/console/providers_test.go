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
	"feuerwache.local/monitor/internal/provider"
)

func TestProviderSettings(t *testing.T) {
	dir := t.TempDir()
	open := func(demo bool) http.Handler {
		t.Helper()
		cfg, err := control.Open("", nil, "", demo)
		if err != nil {
			t.Fatal(err)
		}
		p, err := provider.Open(dir, demo)
		if err != nil {
			t.Fatal(err)
		}
		return HandlerWithLearning(nil, cfg, new(Logs), "", adminPassword, slog.Default(), Learning{Providers: p}, "")
	}
	h := open(false)
	req := func(body string) *http.Request {
		r := serverPost(body)
		r.URL.Path = "/api/providers"
		if body == "" {
			r.Method = http.MethodGet
		}
		return r
	}
	const custom = `{"revision":3,"id":"alamos","rules":{"warning":"messenger","alarm":"alarm","minutes":5,"recovery":"local","outage_only":true}}`
	const enable = `{"revision":1,"id":"ise","enabled":true}`
	for _, tc := range []struct {
		body   string
		mutate func(*http.Request)
		want   int
	}{
		{"", func(r *http.Request) { r.Header.Del("Authorization") }, 401},
		{"", func(r *http.Request) { r.Header.Del("X-Monitor") }, 403},
		{enable, func(r *http.Request) { r.Header.Set("Origin", "https://other.invalid") }, 403},
		{enable, func(r *http.Request) { r.Method = "DELETE" }, 405},
		{enable, func(r *http.Request) { r.Header.Del("Content-Type") }, 415},
		{strings.Repeat("x", 1025), nil, 413},
		{`{"revision":1,"id":"ise","url":"https://other.invalid","enabled":true}`, nil, 400},
		{`{"revision":1,"id":"ise","enabled":true,"enabled":false}`, nil, 400},
		{`{"revision":1,"id":"ise"}`, nil, 400},
		{`{"revision":1,"id":"ise","enabled":null}`, nil, 400},
		{`{"revision":1,"id":"https://other.invalid","enabled":true}`, nil, 422},
	} {
		r := req(tc.body)
		if tc.mutate != nil {
			tc.mutate(r)
		}
		if got := request(h, r).Code; got != tc.want {
			t.Errorf("status %d, want %d", got, tc.want)
		}
	}
	check := func(body string, revision int, active bool) {
		t.Helper()
		w := request(h, req(body))
		var v provider.View
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &v) != nil || v.Revision != revision || v.Demo || len(v.Providers) != 10 || v.IntervalSeconds != 300 {
			t.Fatalf("unexpected view %d %s", w.Code, w.Body.String())
		}
		for _, p := range v.Providers {
			if p.Enabled != (p.ID == "ise" && active) || !p.CheckedAt.IsZero() {
				t.Fatalf("unexpected provider %+v", p)
			}
		}
	}
	check("", 1, false)
	check(enable, 2, true)
	if got := request(h, req(enable)).Code; got != 409 {
		t.Fatalf("stale revision gave %d", got)
	}
	if got := request(open(true), req(enable)).Code; got != 403 {
		t.Fatalf("demo update gave %d", got)
	}
	h = open(false)
	check("", 2, true)
	check(`{"revision":2,"id":"ise","enabled":false}`, 3, false)
	for _, tc := range []struct {
		body   string
		status int
	}{
		{strings.Replace(custom, "5", "3", 1), 422},
		{strings.Replace(custom, "alamos", "divera", 1), 422},
		{strings.Replace(custom, `"rules"`, `"enabled":true,"rules"`, 1), 400},
		{strings.Replace(custom, `"rules"`, `"inherit":true,"rules"`, 1), 400},
		{`{"revision":3,"id":"alamos","inherit":false}`, 400},
	} {
		if got := request(h, req(tc.body)).Code; got != tc.status {
			t.Fatalf("%s gave %d", tc.body, got)
		}
	}
	check(custom, 4, false)
	h = open(false)
	var snapshot provider.View
	if err := json.Unmarshal(request(h, req("")).Body.Bytes(), &snapshot); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, p := range snapshot.Providers {
		if p.ID == "alamos" && p.Rules != nil && p.Rules.OutageOnly && p.Rules.Minutes == 5 && p.SupportsOutageOnly {
			found = true
		}
	}
	if !found {
		t.Fatal("missing Alamos override after restart")
	}
	check(`{"revision":4,"id":"alamos","inherit":true}`, 5, false)
}
