// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package console

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"strings"
	"testing"

	"feuerwache.local/monitor/internal/incidents"
)

func feedbackRequest(body string) *http.Request {
	r := incidentGet("")
	if body != "" {
		r = serverPost(body)
	}
	r.URL.Path = "/api/incidents/feedback"
	return r
}

func TestIncidentFeedbackGuards(t *testing.T) {
	archive := incidentArchive(t)
	h := incidentHandler(t, archive, false)
	const valid = `{"seq":3,"id":"critical","label":"incident","revision":0}`
	check := func(handler http.Handler, r *http.Request, want int) {
		t.Helper()
		w := request(handler, r)
		if w.Code != want || w.Header().Get("Cache-Control") != "no-store" || !json.Valid(w.Body.Bytes()) {
			t.Fatalf("unexpected status or response: got %d, want %d", w.Code, want)
		}
		for _, bad := range []string{"never-expose", "sql:", "test+user", "unreviewed"} {
			if strings.Contains(w.Body.String(), bad) {
				t.Fatal("private or archive data in error response")
			}
		}
	}
	for _, body := range []string{"", valid} {
		for _, tc := range []struct {
			change func(*http.Request)
			status int
		}{
			{func(r *http.Request) { r.Header.Del("Authorization") }, 401},
			{func(r *http.Request) { r.Header.Del("X-Monitor") }, 403},
			{func(r *http.Request) { r.Header.Add("X-Monitor", "1") }, 403},
			{func(r *http.Request) { r.Header.Set("Origin", "https://other.invalid") }, 403},
			{func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") }, 403},
			{func(r *http.Request) { r.Method = http.MethodDelete }, 405},
			{func(r *http.Request) { r.URL.RawQuery = "host=never-expose" }, 400},
		} {
			r := feedbackRequest(body)
			tc.change(r)
			check(h, r, tc.status)
		}
		check(incidentHandler(t, archive, true), feedbackRequest(body), 403)
		check(incidentHandler(t, nil, false), feedbackRequest(body), 503)
	}
	r := feedbackRequest(valid)
	r.Header.Set("Content-Type", "text/plain")
	check(h, r, 415)
	r = feedbackRequest(valid)
	r.Header.Add("Content-Type", "application/json")
	check(h, r, 415)
	check(h, feedbackRequest(strings.Repeat("x", 2049)), 413)
	for _, bad := range []string{
		`{}`, `null`, `[]`, valid + `{}`,
		strings.Replace(valid, `,"revision":0`, "", 1),
		strings.Replace(valid, `"revision":0`, `"revision":null`, 1),
		strings.Replace(valid, `"revision":0`, `"revision":-1`, 1),
		strings.Replace(valid, `"revision":0`, `"revision":0,"revision":1`, 1),
		strings.Replace(valid, `"seq":3`, `"seq":0`, 1),
		strings.Replace(valid, `"seq":3`, `"seq":1.5`, 1),
		strings.Replace(valid, `"seq":3`, `"Seq":3`, 1),
		strings.Replace(valid, `"critical"`, `""`, 1),
		strings.Replace(valid, `"incident"`, `"unreviewed"`, 1),
		strings.Replace(valid, `"incident"`, `"never-expose"`, 1),
		strings.Replace(valid, `"seq"`, `"rule":"never-expose","seq"`, 1),
	} {
		check(h, feedbackRequest(bad), 400)
	}
	check(h, feedbackRequest(strings.Replace(valid, `"critical"`, `"other"`, 1)), 404)
	check(h, feedbackRequest(strings.Replace(valid, `"seq":3`, `"seq":999`, 1)), 404)
	check(h, feedbackRequest(strings.Replace(valid, `"revision":0`, `"revision":1`, 1)), 409)
	check(h, incidentGet("feedback=bad"), 400)
	check(h, incidentGet("feedback=legitimate&feedback=incident"), 400)
	if totals, err := archive.FeedbackCounts(t.Context()); err != nil || totals.Unreviewed != 5 {
		t.Fatal("rejected change persisted")
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	check(h, feedbackRequest(""), 503)
	check(h, feedbackRequest(valid), 503)
}

func TestIncidentFeedbackCountsAndFilters(t *testing.T) {
	h := incidentHandler(t, incidentArchive(t), false)
	counts := func(want map[string]int) {
		t.Helper()
		w := request(h, feedbackRequest(""))
		var got map[string]int
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &got) != nil || !maps.Equal(got, want) {
			t.Fatal("incorrect feedback counts", got, want)
		}
	}
	totals := map[string]int{"unreviewed": 5, "legitimate": 0, "incident": 0, "false_positive": 0, "maintenance": 0, "unclear": 0}
	counts(totals)
	ids := []string{"start", "hint", "critical", "other", "recent"}
	for i, label := range []string{"maintenance", "legitimate", "incident", "unclear", "false_positive"} {
		body := fmt.Sprintf(`{"seq":%d,"id":%q,"label":%q,"revision":0}`, i+1, ids[i], label)
		w := request(h, feedbackRequest(body))
		var saved incidents.Feedback
		var fields map[string]json.RawMessage
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &saved) != nil || saved.Label != label || saved.Revision != 1 || saved.UpdatedAt.IsZero() ||
			json.Unmarshal(w.Body.Bytes(), &fields) != nil || len(fields) != 3 {
			t.Fatal("incorrect feedback response", w.Code)
		}
		if request(h, feedbackRequest(body)).Code != 409 {
			t.Fatal("stale revision succeeded")
		}
		w = request(h, incidentGet("level=all&feedback="+label))
		var page incidents.Page
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &page) != nil || len(page.Items) != 1 || page.Items[0].ID != ids[i] ||
			page.Items[0].Feedback == nil || *page.Items[0].Feedback != saved || page.Pending != 2 || strings.Contains(w.Body.String(), "never-expose") {
			t.Fatal("wrong filtered page")
		}
		totals[label]++
		totals["unreviewed"]--
		counts(totals)
	}
	w := request(h, feedbackRequest(`{"seq":5,"id":"recent","label":"unclear","revision":1}`))
	if w.Code != 200 {
		t.Fatal("edit rejected")
	}
	totals["false_positive"] = 0
	totals["unclear"] = 2
	counts(totals)
	w = request(h, incidentGet("related_to=5&feedback=unclear&host=lin"))
	var page incidents.Page
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &page) != nil || len(page.Items) != 1 || page.Items[0].ID != "other" {
		t.Fatal("combined filters failed")
	}
}

func TestModelComparisonUsesSavedFeedback(t *testing.T) {
	archive := incidentArchive(t)
	h := incidentHandler(t, archive, false)
	get := func() *http.Request {
		r := feedbackRequest("")
		r.URL.Path += "/models"
		return r
	}
	for _, tc := range []struct {
		change func(*http.Request)
		want   int
	}{
		{func(r *http.Request) { r.Header.Del("X-Monitor") }, 403},
		{func(r *http.Request) { r.Header.Del("Authorization") }, 401},
		{func(r *http.Request) { r.Method = http.MethodPost }, 405},
		{func(r *http.Request) { r.Header.Set("Origin", "https://other.invalid") }, 403},
	} {
		req := get()
		tc.change(req)
		if got := request(h, req); got.Code != tc.want {
			t.Fatalf("got %d want %d", got.Code, tc.want)
		}
	}
	if got := request(incidentHandler(t, archive, true), get()); got.Code != 403 {
		t.Fatalf("demo returned %d", got.Code)
	}
	const label = "incident"
	if _, err := archive.SetFeedback(t.Context(), 3, "critical", label, 0); err != nil {
		t.Fatal(err)
	}
	for i := range 3 {
		e := incidents.Event{ID: fmt.Sprintf("private-%d", i), Risk: "medium", Account: "private-user", Analysis: &incidents.Analysis{
			Models:   []incidents.ModelValue{{Known: true, Unusual: true}, {Known: i != 1, Unusual: i == 2}},
			Combined: &incidents.JointVerdict{Known: true, Unusual: i != 0},
		}}
		if err := archive.Add(e, nil); err != nil {
			t.Fatal(err)
		}
		if _, err := archive.SetFeedback(t.Context(), int64(6+i), e.ID, label, 0); err != nil {
			t.Fatal(err)
		}
	}
	read := func() incidents.Comparison {
		w := request(h, get())
		var c incidents.Comparison
		if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" || strings.Contains(w.Body.String(), "private") || json.Unmarshal(w.Body.Bytes(), &c) != nil {
			t.Fatalf("unexpected model comparison %d", w.Code)
		}
		return c
	}
	c := read()
	g := c.Groups[label]
	if c.Limit != 1000 || c.Reviewed != 4 || c.Hybrid != 3 || g == nil || g.Total != 3 || g.Disagreements != 1 || g.Transformer != (incidents.Tally{Known: 3, Unusual: 3}) || g.Frequency != (incidents.Tally{Known: 2, Unusual: 1}) || g.Combined != (incidents.Tally{Known: 3, Unusual: 2}) {
		t.Fatalf("%+v group %+v", c, g)
	}
	if _, err := archive.SetFeedback(t.Context(), 6, "private-0", "unclear", 1); err != nil {
		t.Fatal(err)
	}
	c = read()
	if c.Reviewed != 4 || c.Groups[label].Total != 2 || c.Groups[label].Disagreements != 0 || c.Groups["unclear"].Disagreements != 1 {
		t.Fatalf("correction not reflected %+v", c)
	}
}

func TestSiteModelComparisonOnlyReturnsAggregates(t *testing.T) {
	archive := incidentArchive(t)
	e := incidents.Event{ID: "private-event", Risk: "low", Account: "private-user", TrainingKey: "private-key",
		Analysis: &incidents.Analysis{Sequence: []string{"private-event-label"},
			Models: []incidents.ModelValue{{ModelID: "0123456789abcdef", Name: "private-model", Shadow: true, Known: true, Unusual: true}}}}
	if err := archive.Add(e, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := archive.SetFeedback(t.Context(), 6, e.ID, "incident", 0); err != nil {
		t.Fatal(err)
	}
	r := feedbackRequest("")
	r.URL.Path += "/models"
	w := request(incidentHandler(t, archive, false), r)
	var c incidents.Comparison
	if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" || strings.Contains(w.Body.String(), "private") ||
		json.Unmarshal(w.Body.Bytes(), &c) != nil || len(c.Site.Groups) != 1 {
		t.Fatal("wrong response or private data in model comparison", w.Code)
	}
	g := c.Site.Groups[0]
	if g.ModelID != "0123456789abcdef" || g.Mode != "shadow" || g.KnownIncidents != 1 || g.ConfirmedHits != 1 || g.Total != 1 || c.Hybrid != 0 {
		t.Fatal("missing local model results", g)
	}
}
