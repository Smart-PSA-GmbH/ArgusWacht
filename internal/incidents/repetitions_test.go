// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package incidents

import (
	"fmt"
	"testing"
	"time"
)

func TestCompactWarningsAcrossPages(t *testing.T) {
	dir := t.TempDir()
	s := testStore(t, dir)
	base := time.Now().UTC().Truncate(time.Second)
	var seq int64
	add := func(e Event) {
		t.Helper()
		seq++
		e.At = base.Add(time.Duration(seq) * time.Second)
		if e.ID == "" {
			e.ID = fmt.Sprint(seq)
		}
		if err := s.Add(e, nil); err != nil {
			t.Fatal(err)
		}
	}
	// Old entries fill the remainder of the page behind the noisy source.
	for range 51 {
		add(Event{Risk: "high", Service: "backup"})
	}
	warn := func(scope string, suppressed bool) Event {
		e := Event{Host: "gateway", Service: "docker", Rule: "container_review", Result: "adaptive",
			Action: "exec_create", Scope: scope, Risk: "medium", Route: "messenger", Suppressed: suppressed,
			Pattern: &Pattern{ID: fmt.Sprint(seq + 1), signature: []byte(scope), Count: 1}}
		if !suppressed {
			e.Messenger = "accepted"
		}
		return e
	}
	add(warn("portal", false))
	first := seq
	add(warn("mesh", false))
	second := seq
	for i := range 120 {
		for _, scope := range []string{"portal", "mesh"} {
			e := warn(scope, true)
			if i%2 == 0 {
				e.Action = "exec_start"
			}
			add(e)
			if i < 10 {
				if _, err := s.SetFeedback(t.Context(), seq, fmt.Sprint(seq), "false_positive", 0); err != nil {
					t.Fatal(err)
				}
			}
		}
		if i == 30 {
			add(Event{ID: "rf", Risk: "high", Service: "spectrum", Messenger: "accepted"})
		}
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s = testStore(t, dir)
	summary, err := s.List(t.Context(), Filter{Compact: true})
	if err != nil || len(summary.Items) != 50 || summary.Next != 5 {
		t.Fatalf("compact page length %d cursor %d: %v", len(summary.Items), summary.Next, err)
	}
	if summary.Items[0].ID != "rf" || summary.Items[1].Seq != second || summary.Items[2].Seq != first {
		t.Fatal("repetitions displaced the radio outage or the original warnings")
	}
	for i, item := range summary.Items[1:3] {
		group := item.Repetitions
		if group == nil || group.Count != 120 || group.FalsePositives != 10 ||
			!group.LastAt.Equal(base.Add(time.Duration(seq-int64(i))*time.Second)) ||
			item.Feedback != nil || item.Messenger != "accepted" {
			t.Fatalf("incorrect summary %d: %+v", i, item)
		}
	}
	checkPage(t, s, Filter{Compact: true, Before: summary.Next}, "4", "3", "2", "1")
	checkPage(t, s, Filter{Compact: true, Host: "gateway"}, "53", "52")
	var before int64
	var count int
	for {
		page, err := s.List(t.Context(), Filter{RepeatOf: first, Before: before})
		if err != nil {
			t.Fatal(err)
		}
		for _, item := range page.Items {
			if item.Scope != "portal" || item.Repetitions != nil || before > 0 && item.Seq >= before {
				t.Fatalf("wrong detail %d", item.Seq)
			}
			count++
		}
		if page.Next == 0 {
			if count != 121 || page.Items[len(page.Items)-1].Seq != first {
				t.Fatalf("missing original or repetitions: %d", count)
			}
			break
		}
		before = page.Next
	}
	page, err := s.List(t.Context(), Filter{Feedback: "false_positive"})
	if err != nil || len(page.Items) != 20 {
		t.Fatalf("lost reviews %d: %v", len(page.Items), err)
	}
}

func TestCompactProtectsDeliveriesReviewsAndEscalations(t *testing.T) {
	s := testStore(t, t.TempDir())
	add := func(id string, change func(*Event)) {
		t.Helper()
		e := Event{ID: id, Host: "gateway", Risk: "medium", Route: "messenger", Rule: "review", Suppressed: true,
			Pattern: &Pattern{ID: id, signature: []byte("same"), Count: 1}}
		if change != nil {
			change(&e)
		}
		if err := s.Add(e, nil); err != nil {
			t.Fatal(err)
		}
	}
	original := func(e *Event) { e.Suppressed = false; e.Messenger = "accepted" }
	add("orphan", nil)
	add("original", original)
	add("repeat", nil)
	add("reminder", original)
	add("new-repeat", nil)
	add("app", func(e *Event) { e.LocalAlarm = "queued" })
	add("pending", func(e *Event) { e.Messenger = "pending" })
	add("alarm", func(e *Event) { e.Alarm = "accepted" })
	add("critical", func(e *Event) { e.Risk = "critical" })
	add("high", func(e *Event) { e.Risk = "high" })
	add("combined", func(e *Event) { e.Route = "both" })
	add("failed", func(e *Event) { e.Result = "failed" })
	add("sudo", func(e *Event) { e.Action = "sudo_failure" })
	add("brute", func(e *Event) { e.Rule = "brute_force" })
	add("review", nil)
	if _, err := s.SetFeedback(t.Context(), 15, "review", "incident", 0); err != nil {
		t.Fatal(err)
	}
	page := checkPage(t, s, Filter{Compact: true}, "review", "brute", "sudo", "failed", "combined", "high", "critical", "alarm", "pending", "app", "reminder", "original", "orphan")
	if page.Pending != 1 || page.Items[10].Repetitions.Count != 1 || page.Items[11].Repetitions.Count != 1 {
		t.Fatal("merged two separate deliveries")
	}
	checkPage(t, s, Filter{RepeatOf: 2}, "repeat", "original")
	checkPage(t, s, Filter{RepeatOf: 4}, "new-repeat", "reminder")
	if _, err := s.SetFeedback(t.Context(), 15, "review", "false_positive", 1); err != nil {
		t.Fatal(err)
	}
	page = checkPage(t, s, Filter{Compact: true, Limit: 10}, "brute", "sudo", "failed", "combined", "high", "critical", "alarm", "pending", "app", "reminder")
	if got := page.Items[9].Repetitions; got.Count != 2 || got.FalsePositives != 1 {
		t.Fatalf("missing changed review %+v", got)
	}
	if _, err := s.SetFeedback(t.Context(), 15, "review", "unclear", 2); err != nil {
		t.Fatal(err)
	}
	checkPage(t, s, Filter{Compact: true, Limit: 1}, "review")
	if _, err := s.db.Exec("DELETE FROM events WHERE seq=2"); err != nil {
		t.Fatal(err)
	}
	checkPage(t, s, Filter{Compact: true, Before: 4}, "repeat", "orphan")
}
