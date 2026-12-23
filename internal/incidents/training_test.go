// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package incidents

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"
)

func trainingEvent(i int, key, service, action string) Event {
	return Event{
		ID: fmt.Sprintf("event-%d", i), At: time.Unix(1_750_000_000+int64(i), 0).UTC(),
		Host: "station", Account: "test-account", IP: "192.0.2.1", Scope: "test-scope",
		Service: service, Action: action, Result: "adaptive", Risk: "low", Route: "local",
		TrainingKey: key, Successful: true,
	}
}

func addTrainingEvent(t *testing.T, s *Store, e Event) {
	t.Helper()
	if err := s.Add(e, nil); err != nil {
		t.Fatal(err)
	}
}

func checkTrainingSessions(t *testing.T, s *Store, expected ...[]string) {
	t.Helper()
	got, err := s.TrainingSessions(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(expected) != len(got) || len(got) > 0 && !reflect.DeepEqual(got, expected) {
		t.Fatalf("got %v, want %v", got, expected)
	}
}

func TestTrainingSessionsUseOnlyAttributedLabels(t *testing.T) {
	s := testStore(t, t.TempDir())
	checkTrainingSessions(t, s)
	first := trainingEvent(1, "primary", "keycloak", "login")
	second := trainingEvent(2, "other", "mqtt", "connect")
	third := trainingEvent(3, "other", "mqtt", "publish")
	last := trainingEvent(4, "primary", "php", "roster_read")
	last.Account, last.Host, last.Result = "different-user", "another-host", "allowed"
	addTrainingEvent(t, s, first)
	addTrainingEvent(t, s, second)
	addTrainingEvent(t, s, last)
	addTrainingEvent(t, s, third)
	if _, err := s.SetFeedback(t.Context(), 3, last.ID, "legitimate", 0); err != nil {
		t.Fatal(err)
	}
	checkTrainingSessions(t, s, []string{"mqtt.connect.ok", "mqtt.publish.ok"}, []string{"keycloak.login.ok", "php.roster_read.ok"})
	// A correction made after an earlier fit applies to the next extraction.
	if _, err := s.SetFeedback(t.Context(), 3, last.ID, "incident", 1); err != nil {
		t.Fatal(err)
	}
	checkTrainingSessions(t, s, []string{"mqtt.connect.ok", "mqtt.publish.ok"})
	pub := checkPage(t, s, Filter{Level: "all"}, third.ID, last.ID, second.ID, first.ID)
	for _, e := range pub.Items {
		if e.TrainingKey != "" {
			t.Error("training identifier returned in history")
		}
	}
}

func TestTrainingSessionsCannotBridgeExcludedAccountEvents(t *testing.T) {
	s := testStore(t, t.TempDir())
	for i, test := range []struct {
		modify   func(*Event)
		feedback string
	}{
		{modify: func(e *Event) { e.Successful = false }},
		{modify: func(e *Event) { e.TrainingKey, e.Successful = "", false }},
		{modify: func(e *Event) { e.Result = "failed" }},
		{modify: func(e *Event) { e.Result = "observed_allowed" }},
		{modify: func(e *Event) { e.Risk = "critical" }, feedback: "legitimate"},
		{modify: func(e *Event) { e.Risk = "medium" }},
		{modify: func(e *Event) { e.Rule = "ssh_key" }},
		{modify: func(e *Event) { e.Route = "alarm" }},
		{modify: func(e *Event) { e.Account = "" }},
		{modify: func(e *Event) { e.Action = "not a valid label" }},
		{modify: func(e *Event) { e.At = e.At.Add(-2 * time.Minute) }},
		{modify: func(e *Event) { e.Analysis = &Analysis{Models: []ModelValue{{Known: true, Unusual: true}}} }},
		{feedback: "incident"}, {feedback: "unclear"}, {feedback: "maintenance"}, {feedback: "false_positive"},
	} {
		key := fmt.Sprintf("account-%d", i)
		addTrainingEvent(t, s, trainingEvent(i*3+1, key, "php", "open"))
		middle := trainingEvent(i*3+2, key, "php", "unexpected")
		if test.modify != nil {
			test.modify(&middle)
		}
		addTrainingEvent(t, s, middle)
		if test.feedback != "" {
			if _, err := s.SetFeedback(t.Context(), int64(i*3+2), middle.ID, test.feedback, 0); err != nil {
				t.Fatal(err)
			}
		}
		addTrainingEvent(t, s, trainingEvent(i*3+3, key, "php", "close"))
	}
	checkTrainingSessions(t, s)
}

func TestTrainingSessionsWindowAndGapBoundaries(t *testing.T) {
	s := testStore(t, t.TempDir())
	addTrainingEvent(t, s, trainingEvent(1, "one", "portal", "open"))
	addTrainingEvent(t, s, trainingEvent(601, "one", "portal", "read"))
	addTrainingEvent(t, s, trainingEvent(1202, "one", "portal", "list"))
	addTrainingEvent(t, s, trainingEvent(1203, "one", "portal", "close"))
	want := [][]string{{"portal.open.ok", "portal.read.ok"}, {"portal.list.ok", "portal.close.ok"}}
	for i := range 19 {
		if i%17 == 0 {
			want = append(want, []string{})
		}
		e := trainingEvent(1900+i, "one", "api", fmt.Sprintf("request_%d", i))
		addTrainingEvent(t, s, e)
		want[len(want)-1] = append(want[len(want)-1], "api."+e.Action+".ok")
	}
	checkTrainingSessions(t, s, want...)
}

func TestTrainingSessionsBoundedAndCancellable(t *testing.T) {
	s := testStore(t, t.TempDir())
	tx, err := s.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	for i := range 2 * (trainingSessionLimit + 1) {
		e := trainingEvent(i, fmt.Sprintf("key-%d", i/2), "api", "read")
		if i == 0 || i == 2 {
			e.Action = fmt.Sprintf("open_%d", i)
		}
		if err := addEvent(tx, e, nil); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := s.TrainingSessions(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled training returned %v", err)
	}
	got, err := s.TrainingSessions(t.Context())
	if err != nil || len(got) != trainingSessionLimit || got[0][0] != "api.open_2.ok" {
		t.Fatalf("newest sessions: %d, %v", len(got), err)
	}
	if _, err := s.db.Exec("UPDATE events SET received=0"); err != nil {
		t.Fatal(err)
	}
	checkTrainingSessions(t, s)
}
