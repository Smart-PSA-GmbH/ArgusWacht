// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package incidents

import (
	"errors"
	"reflect"
	"testing"
	"time"
)

func TestFeedbackUpgradeCorrectionAndExpiry(t *testing.T) {
	dir := t.TempDir()
	s := testStore(t, dir)
	// Simulate an existing archive that predates the feedback table.
	if _, err := s.db.Exec("DROP TABLE feedback"); err != nil {
		t.Fatal(err)
	}
	item := Event{ID: "first", Host: "win", Risk: "low", Result: "ok", At: time.Now(), Feedback: &Feedback{Label: "incident", Revision: 9}}
	if err := s.Add(item, []byte("restart-context")); err != nil {
		t.Fatal(err)
	}
	if err := s.Add(Event{ID: "second", Risk: "critical", Alarm: "pending", Rule: "test-rule"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s = testStore(t, dir)
	ctx := t.Context()
	before := checkPage(t, s, Filter{Level: "all", Feedback: "unreviewed"}, "second", "first")
	if before.Items[1].Feedback != nil {
		t.Fatal("ingress supplied a review")
	}
	e := before.Items[1]
	if _, err := s.SetFeedback(ctx, e.Seq, e.ID, "legitimate", 1); !errors.Is(err, ErrFeedbackConflict) {
		t.Fatal("nonzero initial revision accepted", err)
	}
	if _, err := s.SetFeedback(ctx, e.Seq, "second", "incident", 0); !errors.Is(err, ErrEventMissing) {
		t.Fatal("mismatched sequence and id accepted", err)
	}
	f, err := s.SetFeedback(ctx, e.Seq, e.ID, "false_positive", 0)
	if err != nil || f.Revision != 1 || f.UpdatedAt.IsZero() || f.Label != "false_positive" {
		t.Fatal(f, err)
	}
	if _, err := s.SetFeedback(ctx, e.Seq, e.ID, "incident", 0); !errors.Is(err, ErrFeedbackConflict) {
		t.Fatal("stale revision accepted", err)
	}
	f, err = s.SetFeedback(ctx, e.Seq, e.ID, "maintenance", 1)
	if err != nil || f.Revision != 2 || f.Label != "maintenance" {
		t.Fatal(f, err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s = testStore(t, dir)
	checkPage(t, s, Filter{Level: "all", Feedback: "unreviewed"}, "second")
	checkPage(t, s, Filter{Level: "all", Feedback: "false_positive"})
	got := checkPage(t, s, Filter{Level: "all", Feedback: "maintenance"}, "first").Items[0]
	if got.Feedback == nil || *got.Feedback != f {
		t.Fatal("lost feedback after restart")
	}
	got.Feedback = nil
	if !reflect.DeepEqual(got, e) {
		t.Fatal("event modified")
	}
	if counts, err := s.FeedbackCounts(ctx); err != nil || counts != (FeedbackCounts{Unreviewed: 1, Maintenance: 1}) {
		t.Fatal("incorrect counts", counts, err)
	}
	var restored int
	if err := s.Restore(time.Now(), func(id string, _ time.Time, raw []byte) error {
		if id != "first" || string(raw) != "restart-context" {
			t.Fatal("feedback changed restart context")
		}
		restored++
		return nil
	}); err != nil || restored != 1 {
		t.Fatal("lost restart context", err)
	}
	if err := s.Prune(time.Now().Add(31 * 24 * time.Hour)); err != nil {
		t.Fatal(err)
	}
	if counts, err := s.FeedbackCounts(ctx); err != nil || counts != (FeedbackCounts{Unreviewed: 1}) {
		t.Fatal("orphaned review", counts, err)
	}
	if _, err := s.SetFeedback(ctx, e.Seq, e.ID, "unclear", 2); !errors.Is(err, ErrEventMissing) {
		t.Fatal("expired event accepted", err)
	}
}

func TestFeedbackConcurrentEdits(t *testing.T) {
	dir := t.TempDir()
	a, b := testStore(t, dir), testStore(t, dir)
	if err := a.Add(Event{ID: "critical", Risk: "critical", Alarm: "pending", Messenger: "accepted"}, nil); err != nil {
		t.Fatal(err)
	}
	e := checkPage(t, a, Filter{Level: "pending"}, "critical").Items[0]
	for _, rev := range []int64{0, 1} {
		start := make(chan struct{})
		out := make(chan error, 2)
		for s, label := range map[*Store]string{a: "legitimate", b: "incident"} {
			go func() {
				<-start
				_, err := s.SetFeedback(t.Context(), e.Seq, e.ID, label, rev)
				out <- err
			}()
		}
		close(start)
		failure, success := <-out, <-out
		if failure == nil {
			failure, success = success, failure
		}
		if !errors.Is(failure, ErrFeedbackConflict) || success != nil {
			t.Fatal("expected exactly one winner", failure, success)
		}
		got := checkPage(t, a, Filter{Level: "pending"}, "critical").Items[0]
		if got.Feedback == nil || got.Feedback.Revision != rev+1 || got.Alarm != "pending" || got.Messenger != "accepted" || got.Risk != "critical" {
			t.Fatal("unexpected feedback, risk or receipt change")
		}
	}
}

func TestComparisonUsesMostRecentReviewsIncludingCorrections(t *testing.T) {
	s := testStore(t, t.TempDir())
	// Control the review timestamps rather than relying on wall-clock order.
	if _, err := s.db.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i<1001)
 INSERT INTO events(id,received,at,host,account,level,data,alarm,messenger)
 SELECT 'event-'||i,0,0,'h','u',1,'{"analysis":{"models":[{"known":true,"unusual":true},{"known":true,"unusual":true}],"combined":{"known":true,"unusual":true}}}','','' FROM n;
 INSERT INTO feedback(event_seq,label,revision,updated_at)
 SELECT seq,CASE WHEN seq=1 THEN 'unclear' ELSE 'legitimate' END,1,seq FROM events;`); err != nil {
		t.Fatal(err)
	}
	c, err := s.CompareFeedback(t.Context())
	if err != nil || c.Reviewed != 1000 || c.Hybrid != 1000 || c.Groups["unclear"] != nil || c.Groups["legitimate"].Total != 1000 {
		t.Fatalf("invalid review window %+v %v", c, err)
	}
	if _, err := s.SetFeedback(t.Context(), 1, "event-1", "incident", 1); err != nil {
		t.Fatal(err)
	}
	c, err = s.CompareFeedback(t.Context())
	if err != nil || c.Reviewed != 1000 || c.Groups["incident"].Combined.Unusual != 1 || c.Groups["legitimate"].Total != 999 {
		t.Fatalf("correction not reflected %+v %v", c, err)
	}
}
