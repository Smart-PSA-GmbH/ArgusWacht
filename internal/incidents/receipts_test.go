// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package incidents

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestMissingReceiptsCheckOnlyPendingChannels(t *testing.T) {
	s := testStore(t, t.TempDir())
	dir := t.TempDir()
	add := func(n int, alarm, messenger string) string {
		t.Helper()
		id := fmt.Sprintf("%024x", n)
		e := Event{ID: id, At: time.Now().Add(-24 * time.Hour), Risk: "high", Alarm: alarm, Messenger: messenger, Reason: "Original"}
		if err := s.Add(e, nil); err != nil {
			t.Fatal(err)
		}
		return id
	}
	check := func(before time.Time, want ...string) {
		t.Helper()
		var got []string
		if err := s.MissingReceipts(dir, before, func(id, channel string) {
			got = append(got, id+"/"+channel)
		}); err != nil || !slices.Equal(got, want) {
			t.Fatalf("got %v, want %v, error %v", got, want, err)
		}
	}
	a := add(1, "pending", "pending")
	b := add(2, "pending", "pending")
	c := add(3, "pending", "accepted")
	add(4, "preview", "")
	add(5, "", "preview")
	for _, name := range []string{a + ".pending.json", "messenger-" + b + ".accepted.json"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("{}"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, c+".accepted.json"), 0700); err != nil {
		t.Fatal(err)
	}
	check(time.Now().Add(-time.Minute)) // Archive receipt time, independent of the source clock.
	check(time.Time{}, c+"/Alarm", b+"/Alarm", a+"/Messenger")
	if err := s.Receipts(dir, time.Now()); err != nil {
		t.Fatal(err)
	}
	check(time.Time{}, c+"/Alarm", b+"/Alarm", a+"/Messenger")
	p := checkPage(t, s, Filter{Level: "pending"}, c, b, a)
	if p.Pending != 3 || p.Items[0].Alarm != "pending" || p.Items[1].Messenger != "accepted" || p.Items[2].Reason != "Original" {
		t.Fatalf("unexpected status or reason: %+v", p)
	}
}

func TestMissingReceiptsPagesWithoutHoldingDatabase(t *testing.T) {
	s := testStore(t, t.TempDir())
	dir := filepath.Join(t.TempDir(), "missing")
	const count = 156
	for n := range count {
		if err := s.Add(Event{ID: fmt.Sprintf("%024x", n), Risk: "low", Messenger: "pending"}, nil); err != nil {
			t.Fatal(err)
		}
	}
	var calls int
	err := s.MissingReceipts(dir, time.Time{}, func(id, channel string) {
		if s.db.Stats().InUse != 0 || channel != "Messenger" || id != fmt.Sprintf("%024x", count-1-calls) {
			t.Fatalf("incorrect scan at row %d: %s %s", calls, channel, id)
		}
		calls++
	})
	if err != nil || calls != count {
		t.Fatalf("got %d open channels, err=%v", calls, err)
	}
}
