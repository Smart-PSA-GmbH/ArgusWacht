// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package console

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"feuerwache.local/monitor/internal/control"
	"feuerwache.local/monitor/internal/incidents"
)

func incidentArchive(t *testing.T) *incidents.Store {
	t.Helper()
	store, err := incidents.Open(filepath.Join(t.TempDir(), "state"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	at := time.Date(2026, 1, 2, 10, 0, 0, 0, time.UTC)
	for _, e := range []incidents.Event{
		{ID: "start", At: at, Host: "lin", Account: "test+user", Risk: "low", Route: "local"},
		{ID: "hint", At: at.Add(time.Minute), Host: "lin", Account: "test+user", Risk: "medium", Route: "messenger", Messenger: "preview"},
		{ID: "critical", At: at.Add(2 * time.Minute), Host: "lin", Account: "test+user", Risk: "critical", Rule: "brute_force", Route: "both", Alarm: "pending", Messenger: "pending"},
		{ID: "other", At: at.Add(time.Minute), Host: "lin", Account: "another", Risk: "high", Suppressed: true},
		{ID: "recent", At: at, Host: "gateway", Account: "test+user", Risk: "high", Messenger: "pending", Route: "messenger"},
	} {
		e.Service, e.Action, e.Result, e.IP = "ssh", "login", "failed", "192.0.2.3"
		if e.ID == "other" || e.ID == "recent" {
			e.Principal = "never-expose"
		}
		if err := store.Add(e, []byte(`{"private-context":"never-expose"}`)); err != nil {
			t.Fatal(err)
		}
	}
	return store
}

func incidentHandler(t *testing.T, archive *incidents.Store, demo bool) http.Handler {
	t.Helper()
	cfg, err := control.Open("", nil, "", demo)
	if err != nil {
		t.Fatal(err)
	}
	password := adminPassword
	if demo {
		password = ""
	}
	return HandlerWithLearning(nil, cfg, new(Logs), "", password, slog.Default(), Learning{Archive: archive}, "")
}

func incidentGet(query string) *http.Request {
	r := httptest.NewRequest(http.MethodGet, serverOrigin+"/api/incidents", nil)
	r.URL.RawQuery = query
	r.SetBasicAuth("admin", adminPassword)
	r.Header.Set("X-Monitor", "1")
	r.Header.Set("Sec-Fetch-Site", "same-origin")
	return r
}

func TestIncidentIPAttributionPreservesHistoricalDecisions(t *testing.T) {
	store := incidentArchive(t)
	for id, origin := range map[string]incidents.IPOrigin{
		"legacy":   {},
		"then":     {IPCountry: "DE", IPCountryEdition: "2025-01-01"},
		"unmapped": {IPCountryEdition: "2025-01-01"},
	} {
		e := incidents.Event{ID: id, Host: "gateway", IP: "31.151.1.1", At: time.Now(), Service: "ssh", Action: "login",
			Risk: "critical", Rule: "brute_force", Analysis: &incidents.Analysis{Score: 90}, IPOrigin: origin}
		if err := store.Add(e, nil); err != nil {
			t.Fatal(err)
		}
	}
	h := incidentHandler(t, store, false)
	w := request(h, incidentGet("host=gateway&level=critical"))
	var p incidents.Page
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &p) != nil || len(p.Items) != 3 {
		t.Fatal(w.Code, w.Body.String())
	}
	for _, e := range p.Items {
		if e.Analysis.Score != 90 || e.Rule != "brute_force" || !e.IPPublic || e.IPASN != 33915 || e.IPNetwork == "" || e.IPPrefix == "" || e.IPNetworkEdition == "" {
			t.Fatalf("changed decision or missing local network: %+v", e)
		}
		switch e.ID {
		case "legacy":
			if !e.IPCountryCurrent || e.IPCountry != "NL" || e.IPCountryEdition == "" {
				t.Fatal(e)
			}
		case "then", "unmapped":
			if e.IPCountryCurrent || e.IPCountryEdition != "2025-01-01" || (e.ID == "then" && e.IPCountry != "DE") || (e.ID == "unmapped" && e.IPCountry != "") {
				t.Fatal(e)
			}
		}
	}
}

func TestIncidentAPIAccess(t *testing.T) {
	h := incidentHandler(t, incidentArchive(t), false)
	for _, tc := range []struct {
		change func(*http.Request)
		want   int
	}{
		{func(r *http.Request) { r.Header.Del("Authorization") }, 401},
		{func(r *http.Request) { r.SetBasicAuth("admin", "wrong") }, 401},
		{func(r *http.Request) { r.Header.Del("X-Monitor") }, 403},
		{func(r *http.Request) { r.Header.Set("X-Monitor", "0") }, 403},
		{func(r *http.Request) { r.Header.Add("X-Monitor", "1") }, 403},
		{func(r *http.Request) { r.Header.Set("Origin", "https://other.invalid") }, 403},
		{func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") }, 403},
		{func(r *http.Request) { r.Method = http.MethodPost }, 405},
	} {
		r := incidentGet("level=all")
		tc.change(r)
		w := request(h, r)
		if w.Code != tc.want || strings.Contains(w.Body.String(), "test+user") || strings.Contains(w.Body.String(), "never-expose") {
			t.Errorf("protected history returned %d (want %d) or leaked data", w.Code, tc.want)
		}
	}
}

func TestIncidentAPIDisabledAndDemo(t *testing.T) {
	for _, demo := range []bool{false, true} {
		var archive *incidents.Store
		r := incidentGet("level=all")
		if demo {
			// A demo must still conceal a mistakenly supplied live store.
			archive = incidentArchive(t)
			r.Header.Del("Authorization")
		}
		w := request(incidentHandler(t, archive, demo), r)
		var page incidents.Page
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &page) != nil || page.Available ||
			page.Items == nil || len(page.Items) != 0 || page.Next != 0 || page.Pending != 0 {
			t.Errorf("disabled archive exposed data or failed to return an empty array (demo=%t)", demo)
		}
	}
}

func TestIncidentAPIPageAndFilters(t *testing.T) {
	archive := incidentArchive(t)
	h := incidentHandler(t, archive, false)
	read := func(query string, pending int, ids ...string) incidents.Page {
		t.Helper()
		w := request(h, incidentGet(query))
		var page incidents.Page
		if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(w.Body.Bytes(), &page) != nil ||
			!page.Available || page.Items == nil || page.Pending != pending || len(page.Items) != len(ids) {
			t.Fatalf("unexpected page for %q: status %d, count %d, pending %d", query, w.Code, len(page.Items), page.Pending)
		}
		for i, item := range page.Items {
			if item.ID != ids[i] || item.Seq < 1 || item.At.IsZero() {
				t.Fatalf("unexpected item at index %d for %q", i, query)
			}
		}
		return page
	}
	read("", 2, "recent", "other", "critical", "hint")
	first := read("level=incident&limit=2", 2, "recent", "other")
	if first.Next != first.Items[1].Seq || !first.Items[1].Suppressed {
		t.Fatal("wrong continuation cursor or suppression state")
	}
	second := read("level=incident&limit=2&before="+strconv.FormatInt(first.Next, 10), 2, "critical", "hint")
	if second.Next != 0 || second.Items[1].Messenger != "preview" {
		t.Fatal("wrong final page or preview state")
	}
	read("level=critical&limit=50", 2, "critical")
	read("level=pending", 2, "recent", "critical")
	read("level=all&host=unknown", 2)
	read("level=all&related_to=5", 2, "recent", "other")
	read("level=all&related_to=2", 2)
	read("level=all&related_to=5&host=lin", 2, "other")
	query := url.Values{
		"level": {"all"}, "host": {"lin"}, "account": {"test+user"}, "limit": {"50"},
		"since": {"2026-01-02T10:00:00.000Z"}, "until": {"2026-01-02T11:01:00+01:00"},
	}
	read(query.Encode(), 2, "hint", "start")
	if err := archive.Accepted("critical", false); err != nil {
		t.Fatal(err)
	}
	entry := read("level=pending&host=lin", 2, "critical").Items[0]
	if entry.Alarm != "accepted" || entry.Messenger != "pending" || entry.Route != "both" {
		t.Fatal("channel status was not updated independently")
	}
	if err := archive.Accepted("critical", true); err != nil {
		t.Fatal(err)
	}
	read("level=pending", 1, "recent")
}

func TestIncidentAPIFieldsAndErrors(t *testing.T) {
	archive := incidentArchive(t)
	h := incidentHandler(t, archive, false)
	w := request(h, incidentGet("level=critical"))
	var fields map[string]json.RawMessage
	var items []map[string]json.RawMessage
	if w.Code != 200 || strings.Contains(w.Body.String(), "never-expose") || json.Unmarshal(w.Body.Bytes(), &fields) != nil ||
		json.Unmarshal(fields["items"], &items) != nil || len(items) != 1 {
		t.Fatal("invalid incident page or exposed private context")
	}
	exact := func(data map[string]json.RawMessage, keys string) {
		t.Helper()
		names := strings.Fields(keys)
		if len(data) != len(names) || slices.ContainsFunc(names, func(k string) bool { return data[k] == nil }) {
			t.Fatalf("unexpected response fields, want %s", keys)
		}
	}
	exact(fields, "available items next pending retention")
	exact(items[0], "seq id at host service action account ip scope result risk rule reason route suppressed alarm messenger")
	var retention map[string]json.RawMessage
	if err := json.Unmarshal(fields["retention"], &retention); err != nil {
		t.Fatal(err)
	}
	exact(retention, "normal warning incident receipts")
	for _, query := range []string{
		"host=one&host=two", "unknown=never-expose", "level=unknown", "before=-1", "before=bad",
		"limit=0", "limit=101", "limit=one", "host=%zz", "account=" + strings.Repeat("x", 513),
		"host=" + strings.Repeat("h", 64), "since=bad", "until=bad",
		"since=2026-01-03T00:00:00Z&until=2026-01-02T00:00:00Z",
	} {
		w := request(h, incidentGet(query))
		if w.Code != 400 || !json.Valid(w.Body.Bytes()) || strings.Contains(w.Body.String(), "never-expose") {
			t.Errorf("invalid filter returned %d or leaked data", w.Code)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	w = request(h, incidentGet("level=all"))
	if w.Code != 503 || strings.Contains(w.Body.String(), "sql:") {
		t.Fatal("database failure was hidden or disclosed internal error")
	}
}

func TestIncidentCompactViewAndDrillDown(t *testing.T) {
	s := incidentArchive(t)
	h := incidentHandler(t, s, false)
	at := time.Now().UTC().Truncate(time.Second)
	for i, action := range []string{"exec_create", "exec_start", "exec_create", "exec_start"} {
		e := incidents.Event{
			ID: "docker-" + strconv.Itoa(i), At: at.Add(time.Duration(i/2) * time.Minute),
			Host: "gateway", Service: "docker", Action: action, Scope: "portal", Rule: "container_review",
			Result: "adaptive", Risk: "medium", Route: "messenger",
		}
		pattern, err := s.Recognize(e, "private-match-context", true, 5*time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		e.Pattern = pattern
		e.Suppressed = i != 0
		if i == 0 {
			e.Messenger = "accepted"
		}
		if err := s.Add(e, nil); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.SetFeedback(t.Context(), 7, "docker-1", "false_positive", 0); err != nil {
		t.Fatal(err)
	}
	get := func(query string) incidents.Page {
		t.Helper()
		w := request(h, incidentGet(query))
		var page incidents.Page
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &page) != nil || strings.Contains(w.Body.String(), "private-match-context") {
			t.Fatalf("invalid response for %q: %d", query, w.Code)
		}
		return page
	}
	page := get("level=incident&view=compact&limit=2")
	if len(page.Items) != 2 || page.Items[0].ID != "docker-0" || page.Items[1].ID != "recent" || page.Next != 5 ||
		page.Pending != 2 || page.Items[0].Feedback != nil {
		t.Fatalf("unexpected page %+v", page)
	}
	if group := page.Items[0].Repetitions; group == nil || group.Count != 3 || group.FalsePositives != 1 || !group.LastAt.Equal(at.Add(time.Minute)) {
		t.Fatalf("unexpected summary %+v", group)
	}
	for _, query := range []string{"level=incident&repeat_of=6", "level=incident&limit=4"} {
		p := get(query)
		if len(p.Items) != 4 || p.Items[3].ID != "docker-0" || p.Items[2].Feedback == nil || p.Items[3].Repetitions != nil {
			t.Fatalf("unexpected raw page %+v", p)
		}
	}
	for _, query := range []string{"view=unknown", "view=compact&view=compact", "view=compact&feedback=false_positive", "view=compact&level=all", "view=compact&repeat_of=6", "view=compact&related_to=6", "view=compact&since=2026-01-02T10:00:00Z", "repeat_of=0", "repeat_of=bad", "repeat_of=-1"} {
		if w := request(h, incidentGet(query)); w.Code != 400 {
			t.Errorf("invalid query %q returned %d", query, w.Code)
		}
	}
}
