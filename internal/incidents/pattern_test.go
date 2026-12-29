// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package incidents

import (
	"fmt"
	"testing"
	"time"
)

func patternEmitter(t *testing.T, s *Store, messenger, local string) func(time.Duration) *Pattern {
	t.Helper()
	at := time.Now().UTC().Truncate(time.Second)
	n := 0
	return func(gap time.Duration) *Pattern {
		t.Helper()
		at = at.Add(gap)
		n++
		e := Event{ID: fmt.Sprint(n), At: at, Host: "edge", Service: "mqtt", Action: "subscribe",
			Rule: "review", Risk: "medium", Route: "messenger"}
		p, err := s.Recognize(e, "same", true, 0)
		if err != nil {
			t.Fatal(err)
		}
		e.Pattern, e.Suppressed = p, p.Reason != ""
		if !e.Suppressed {
			e.Messenger, e.LocalAlarm = messenger, local
		}
		if err := s.Add(e, nil); err != nil {
			t.Fatal(err)
		}
		return p
	}
}

func TestPatternFeedbackExpiresAndDoesNotDrift(t *testing.T) {
	for _, drift := range []bool{false, true} {
		s := testStore(t, t.TempDir())
		emit := patternEmitter(t, s, "accepted", "")
		first := emit(0)
		if _, err := s.SetFeedback(t.Context(), 1, first.ID, "false_positive", 0); err != nil {
			t.Fatal(err)
		}
		period, n := 10*time.Minute, 143
		if drift {
			period, n = 30*time.Second, 50
		}
		gap := period
		for i := 1; i <= n; i++ {
			if drift && i == 26 {
				gap = 31 * time.Second
			}
			p := emit(gap)
			if i >= 3 && (p.ID != first.ID || p.IntervalSeconds != period.Seconds() || p.Reason != "false_positive") {
				t.Fatalf("lost stable period at %d: %+v", i, p)
			}
		}
		if drift {
			gap = 32 * time.Second
		}
		reset := emit(gap)
		if reset.ID == first.ID || reset.Count != 1 || reset.Reason != "" {
			t.Fatalf("age or drift inherited review: %+v", reset)
		}
		for i := 1; i <= 3; i++ {
			p := emit(gap)
			if p.Reason == "false_positive" || i == 3 && p.ID != reset.ID {
				t.Fatalf("run bridged a break: %+v", p)
			}
		}
		if err := s.Prune(time.Now().Add(400 * 24 * time.Hour)); err != nil {
			t.Fatal(err)
		}
		var left int
		if err := s.db.QueryRow("SELECT count(*) FROM pattern_events").Scan(&left); err != nil || left != 0 {
			t.Fatalf("pattern index outlived event: %d %v", left, err)
		}
	}
}

func TestPatternDeliveryEvidence(t *testing.T) {
	for _, tc := range []struct {
		messenger, local, reason string
	}{
		{"accepted", "", "recurring"}, {"preview", "queued", "recurring"},
		{"preview", "", ""}, {"preview", "no_devices", ""}, {"preview", "failed", ""},
		{"pending", "queued", ""}, {"pending", "", ""},
	} {
		s := testStore(t, t.TempDir())
		emit := patternEmitter(t, s, tc.messenger, tc.local)
		for range 3 {
			emit(time.Minute)
		}
		if got := emit(time.Minute); got.Reason != tc.reason || got.Count != 4 {
			t.Errorf("evidence %+v gave %+v", tc, got)
		}
	}
}
