// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package incidents

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"
	"time"
)

func TestLocalAlarmIndependentOfHTTPReceipts(t *testing.T) {
	dir := t.TempDir()
	s := testStore(t, dir)
	e := Event{ID: "both", At: time.Now().UTC(), Risk: "critical", Route: "both",
		Alarm: "pending", Messenger: "pending", TrainingKey: "private",
		Analysis: &Analysis{Score: 95, Explanation: "Test"}}
	if err := s.Add(e, []byte("resume")); err != nil {
		t.Fatal(err)
	}
	original := checkPage(t, s, Filter{Level: "pending"}, e.ID).Items[0]
	if b, err := json.Marshal(original); err != nil || bytes.Contains(b, []byte("local_alarm")) {
		t.Fatal("event without local delivery should omit local_alarm")
	}
	if _, err := s.SetFeedback(t.Context(), original.Seq, e.ID, "incident", 0); err != nil {
		t.Fatal(err)
	}
	if err := s.Accepted(e.ID, false); err != nil {
		t.Fatal(err)
	}
	// A newer writer may already have stored fields this version cannot decode.
	raw, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	raw = append(raw[:len(raw)-1], `,"future":{"count":9007199254740993}}`...)
	if _, err := s.db.Exec("UPDATE events SET data=? WHERE id=?", raw, e.ID); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct{ status, want string }{
		{"no_devices", "no_devices"}, {"failed", "failed"}, {"queued", "queued"},
		{"failed", "queued"}, {"no_devices", "queued"}, {"queued", "queued"},
	} {
		if err := s.SetLocalAlarm(e.ID, step.status); err != nil {
			t.Fatal(err)
		}
		page := checkPage(t, s, Filter{Level: "pending"}, e.ID)
		item := page.Items[0]
		if item.LocalAlarm != step.want || item.Alarm != "accepted" || item.Messenger != "pending" ||
			item.Feedback == nil || item.Feedback.Label != "incident" || item.TrainingKey != "" || page.Pending != 1 {
			t.Fatalf("local update %q changed archive or delivery state", step.status)
		}
	}
	var data, resume []byte
	var kind string
	if err := s.db.QueryRow("SELECT data, typeof(data), resume FROM events WHERE id=?", e.ID).Scan(&data, &kind, &resume); err != nil {
		t.Fatal(err)
	}
	var before, after map[string]json.RawMessage
	if kind != "blob" || string(resume) != "resume" || json.Unmarshal(raw, &before) != nil || json.Unmarshal(data, &after) != nil {
		t.Fatal("event or resume data damaged")
	}
	delete(after, "local_alarm")
	if !reflect.DeepEqual(before, after) {
		t.Fatal("local update changed other fields")
	}
	if err := s.Accepted(e.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s = testStore(t, dir)
	item := checkPage(t, s, Filter{}, e.ID).Items[0]
	if item.LocalAlarm != "queued" || item.Alarm != "accepted" || item.Messenger != "accepted" {
		t.Fatal("incorrect delivery status after reopening")
	}
	checkPage(t, s, Filter{Level: "pending"})
}

func TestLocalAlarmOnly(t *testing.T) {
	s := testStore(t, t.TempDir())
	if err := s.Add(Event{ID: "invalid", Risk: "critical", LocalAlarm: "pending"}, nil); err == nil {
		t.Fatal("invalid initial local status accepted")
	}
	if err := s.Add(Event{ID: "local", Risk: "critical", LocalAlarm: "failed"}, nil); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []string{"", "pending", "accepted", "QUEUED"} {
		if err := s.SetLocalAlarm("local", invalid); err == nil {
			t.Fatalf("status %q accepted", invalid)
		}
	}
	if err := s.SetLocalAlarm("missing", "queued"); err != ErrEventMissing {
		t.Fatalf("missing event: %v", err)
	}
	p := checkPage(t, s, Filter{}, "local")
	if p.Items[0].LocalAlarm != "failed" || p.Pending != 0 {
		t.Fatal("local failure treated as pending HTTP delivery")
	}
	checkPage(t, s, Filter{Level: "pending"})
}
