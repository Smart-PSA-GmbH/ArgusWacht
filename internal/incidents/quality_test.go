// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package incidents

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

func TestSiteQualitySeparatesFitAndModeAndCountsAbstentions(t *testing.T) {
	const a, b = "0123456789abcdef", "1234567890abcdef"
	s := testStore(t, t.TempDir())
	for i, row := range []struct {
		id                     string
		shadow, known, unusual bool
		label                  string
	}{
		{a, true, true, true, "incident"},
		{a, true, true, false, "incident"},
		{a, true, true, true, "legitimate"},
		{a, true, true, true, "false_positive"},
		{a, true, true, false, "legitimate"},
		{a, true, true, true, "maintenance"},
		{a, true, true, true, "unclear"},
		{a, true, false, true, "incident"},
		{a, true, true, true, ""},
		{a, true, false, false, ""},
		{a, false, true, true, "incident"},
		{b, true, true, true, "false_positive"},
		{"", false, true, true, "incident"},
		{"private-account", false, true, true, "incident"},
	} {
		m := ModelValue{ModelID: row.id, Shadow: row.shadow, Known: row.known, Unusual: row.unusual}
		e := Event{ID: fmt.Sprintf("event-%d", i+1), Risk: "low", Analysis: &Analysis{Models: []ModelValue{m}}}
		if err := s.Add(e, nil); err != nil {
			t.Fatal(err)
		}
		if row.label != "" {
			if _, err := s.SetFeedback(t.Context(), int64(i+1), e.ID, row.label, 0); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := s.Add(Event{ID: "without", Risk: "low"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.Add(Event{ID: "hybrid", Risk: "low", Analysis: &Analysis{Models: []ModelValue{{ModelID: a}, {}}}}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec("UPDATE events SET received=seq*1000"); err != nil {
		t.Fatal(err)
	}
	read := func() *SiteGroup {
		t.Helper()
		c, err := s.CompareFeedback(t.Context())
		if err != nil || c.Site.Examined != 16 || len(c.Site.Groups) != 3 || c.Hybrid != 0 {
			t.Fatalf("bad window %+v %v", c, err)
		}
		newer, active, shadow := c.Site.Groups[0], c.Site.Groups[1], c.Site.Groups[2]
		if newer.ModelID != b || newer.Mode != "shadow" || newer.Total != 1 || newer.FalseHints != 1 ||
			active.ModelID != a || active.Mode != "active" || active.Total != 1 || active.ConfirmedHits != 1 {
			t.Fatal("mixed models or modes", newer, active)
		}
		return shadow
	}
	want := SiteGroup{ModelID: a, Mode: "shadow", FirstReceived: time.Unix(1, 0).UTC(), LastReceived: time.Unix(10, 0).UTC(),
		Total: 10, Known: 8, NoVerdict: 2, Flagged: 6, Reviewed: 8, KnownIncidents: 2, ConfirmedHits: 1,
		IncidentsWithoutVerdict: 1, KnownNormal: 3, FalseHints: 2}
	if got := read(); *got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	if _, err := s.SetFeedback(t.Context(), 1, "event-1", "false_positive", 1); err != nil {
		t.Fatal(err)
	}
	want.KnownIncidents--
	want.ConfirmedHits--
	want.KnownNormal++
	want.FalseHints++
	if got := read(); *got != want {
		t.Fatalf("correction got %+v, want %+v", got, want)
	}
}

func TestSiteQualityUsesBoundedReceiptWindow(t *testing.T) {
	s := testStore(t, t.TempDir())
	if _, err := s.db.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i<1001)
 INSERT INTO events(id,received,at,host,account,level,data,alarm,messenger)
 SELECT 'event-'||i,i,0,'h','u',1,
 CASE WHEN i=1 THEN '{"analysis":{"models":[{"model_id":"0000000000000001","known":true,"unusual":true}]}}'
 ELSE '{}' END,'','' FROM n;`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetFeedback(t.Context(), 1, "event-1", "incident", 0); err != nil {
		t.Fatal(err)
	}
	c, err := s.CompareFeedback(t.Context())
	if err != nil || c.Reviewed != 1 || c.Site.Limit != 1000 || c.Site.Examined != 1000 || len(c.Site.Groups) != 0 {
		t.Fatalf("old feedback changed the receipt window %+v %v", c, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := s.CompareFeedback(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal("cancelled comparison", err)
	}
}
