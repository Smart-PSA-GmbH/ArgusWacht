// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package incidents

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func testStore(t *testing.T, dir string) *Store {
	t.Helper()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	return s
}

func checkPage(t *testing.T, s *Store, filter Filter, ids ...string) Page {
	t.Helper()
	p, err := s.List(t.Context(), filter)
	if err != nil || !p.Available || p.Items == nil {
		t.Fatalf("list failed: %v", err)
	}
	var got []string
	for _, e := range p.Items {
		got = append(got, e.ID)
	}
	if !slices.Equal(got, ids) {
		t.Fatalf("%+v got %v, want %v", filter, got, ids)
	}
	return p
}

func TestAvailabilityAndIncidentCommitTogether(t *testing.T) {
	dir := t.TempDir()
	s := testStore(t, dir)
	key := AvailabilityKey{Host: "station", Service: "unit.portal"}
	now := time.Now().UTC()
	warning := AvailabilityState{Instance: 2, Start: 3, Since: now, Warned: now}
	item := Event{ID: "warn", At: now, Host: key.Host, Service: key.Service, Risk: "high", Messenger: "pending"}
	if err := s.SaveAvailability(key, warning, &item); err != nil {
		t.Fatal(err)
	}
	escalated := warning
	escalated.Escalated = true
	// A duplicate incident ID must also roll back the state change.
	if err := s.SaveAvailability(key, escalated, &item); err == nil {
		t.Fatal("duplicate incident accepted")
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s = testStore(t, dir)
	items, err := s.Availability()
	if err != nil || len(items) != 1 || items[key] != warning {
		t.Fatalf("wrong state after restart: %v %v", items, err)
	}
	if err := s.SaveAvailability(key, AvailabilityState{}, nil); err != nil {
		t.Fatal(err)
	}
	if items, err = s.Availability(); err != nil || len(items) != 0 {
		t.Fatalf("cleared state retained: %v %v", items, err)
	}
	checkPage(t, s, Filter{Level: "all"}, item.ID)
}

func TestStoreReopenAndFilters(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state #1")
	s := testStore(t, dir)
	when := time.Date(2026, 1, 1, 12, 0, 0, 123000000, time.UTC)
	for i, level := range []string{"low", "medium", "critical", "high"} {
		e := Event{ID: fmt.Sprint(i), Risk: level, Host: "wache", Account: `DOMAIN\ops`, At: when.Add(time.Duration(i) * time.Millisecond), Service: "rdp", Action: "login"}
		if i == 1 {
			e.Account = "other"
		}
		if i == 2 {
			e.Alarm = "pending"
			e.Messenger = "pending"
		}
		if i == 3 {
			e.Host = "portal"
			e.At = when.Add(-time.Hour)
		}
		if err := s.Add(e, []byte(`{"principal":"private-restart-data"}`)); err != nil {
			t.Fatal(err)
		}
		if err := s.Add(e, nil); err == nil {
			t.Fatal("duplicate id accepted")
		}
	}
	if err := s.Add(Event{ID: "bad", Risk: "unknown"}, nil); err == nil {
		t.Fatal("unknown risk accepted")
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s = testStore(t, dir)
	if ok, err := s.Exists("2"); !ok || err != nil {
		t.Fatal("lost row after restart", err)
	}
	if ok, err := s.Exists("bad"); ok || err != nil {
		t.Fatal("unexpected row", err)
	}
	p := checkPage(t, s, Filter{}, "3", "2", "1")
	if p.Retention != (Retention{30, 90, 365, 365}) || p.Pending != 1 {
		t.Fatalf("unexpected defaults or pending count: %v %d", p.Retention, p.Pending)
	}
	raw, err := json.Marshal(p)
	if err != nil || bytes.Contains(raw, []byte("private-restart-data")) || bytes.Contains(raw, []byte("resume")) {
		t.Fatal("restart data in page")
	}
	checkPage(t, s, Filter{Level: "critical"}, "2")
	checkPage(t, s, Filter{Level: "pending"}, "2")
	checkPage(t, s, Filter{Level: "all", Host: "wache", Account: `DOMAIN\ops`}, "2", "0")
	checkPage(t, s, Filter{Account: "' OR 1=1 --"})
	checkPage(t, s, Filter{Level: "all", Since: when, Until: when.Add(time.Millisecond)}, "1", "0")
	checkPage(t, s, Filter{Level: "all", Since: when, Until: when}, "0")
	p = checkPage(t, s, Filter{Level: "all", Limit: 2}, "3", "2")
	if p.Next <= 0 || p.Next != p.Items[1].Seq {
		t.Fatal("missing cursor")
	}
	if err := s.Add(Event{ID: "4", Risk: "high", At: when}, nil); err != nil {
		t.Fatal(err)
	}
	if checkPage(t, s, Filter{Level: "all", Limit: 2, Before: p.Next}, "1", "0").Next != 0 {
		t.Fatal("spurious terminal cursor")
	}
	for _, bad := range []Filter{{Level: "bad"}, {Limit: -1}, {Limit: 101}, {Before: -1}, {Since: when, Until: when.Add(-time.Second)}, {Host: strings.Repeat("x", 64)}, {Account: strings.Repeat("x", 513)}} {
		if _, err := s.List(t.Context(), bad); !errors.Is(err, ErrFilter) {
			t.Fatalf("invalid filter accepted: %v", err)
		}
	}
}

func TestStorePermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX file modes")
	}
	root := t.TempDir()
	dir := filepath.Join(root, "state")
	s := testStore(t, dir)
	if err := s.Add(Event{ID: "1", Risk: "low"}, nil); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"", "incidents.sqlite", "incidents.sqlite-wal", "incidents.sqlite-shm"} {
		info, err := os.Stat(filepath.Join(dir, name))
		if err != nil || info.Mode().Perm()&0077 != 0 {
			t.Fatalf("private permissions for %q: %v, %v", name, info, err)
		}
	}
	for i, name := range []string{"", "incidents.sqlite", "incidents.sqlite-wal", "incidents.sqlite-shm", "incidents.sqlite-journal"} {
		dir := filepath.Join(root, fmt.Sprintf("unsafe-%d", i))
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, name)
		if name != "" {
			if err := os.WriteFile(path, nil, 0600); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.Chmod(path, 0777); err != nil {
			t.Fatal(err)
		}
		if got, err := Open(dir); err == nil {
			got.Close()
			t.Fatalf("unsafe %q accepted", name)
		}
	}
}

func TestStoreRestoreAndPrune(t *testing.T) {
	dir := t.TempDir()
	config := filepath.Join(dir, "retention.json")
	for _, bad := range []string{`{}`, `{"normal":0,"warning":2,"incident":3,"receipts":4}`, `{"normal":1,"warning":2,"incident":3,"receipts":3651}`, `{"normal":1,"normal":2,"warning":2,"incident":3,"receipts":4}`} {
		if err := os.WriteFile(config, []byte(bad), 0600); err != nil {
			t.Fatal(err)
		}
		if got, err := Open(dir); err == nil {
			got.Close()
			t.Fatal("bad retention accepted")
		}
	}
	if err := os.WriteFile(config, []byte(`{"normal":1,"warning":2,"incident":3,"receipts":4}`), 0600); err != nil {
		t.Fatal(err)
	}
	s := testStore(t, dir)
	const day = 24 * time.Hour
	now := time.Now().UTC().Truncate(time.Millisecond)
	for _, tc := range []struct {
		id, risk string
		age      time.Duration
	}{
		{"expired", "low", day + time.Millisecond}, {"boundary", "low", day}, {"medium", "medium", day + time.Hour},
		{"high", "high", 2*day + time.Millisecond}, {"critical", "critical", 3 * day}, {"pending", "critical", 9 * day},
		{"live", "low", time.Minute}, {"edge", "low", time.Hour}, {"stale", "low", time.Hour + time.Millisecond},
	} {
		e := Event{ID: tc.id, Risk: tc.risk, At: time.Unix(1, 0)}
		if e.ID == "pending" {
			e.Alarm = "pending"
			e.Messenger = "pending"
		}
		if err := s.Add(e, []byte(tc.id)); err != nil {
			t.Fatal(err)
		}
		// Expiry follows receipt time even for badly skewed host clocks.
		if _, err := s.db.Exec("UPDATE events SET received=? WHERE id=?", now.Add(-tc.age).UnixMilli(), tc.id); err != nil {
			t.Fatal(err)
		}
	}
	stop := errors.New("stop")
	if err := s.Restore(now, func(string, time.Time, []byte) error { return stop }); !errors.Is(err, stop) {
		t.Fatal("restore swallowed error")
	}
	var seen []string
	if err := s.Restore(now, func(id string, at time.Time, data []byte) error {
		if string(data) != id || at.Before(now.Add(-time.Hour)) {
			t.Fatal("invalid replay")
		}
		seen = append(seen, id)
		return nil
	}); err != nil || !slices.Equal(seen, []string{"live", "edge"}) {
		t.Fatal("restore order or boundary", seen, err)
	}
	if err := s.Prune(now); err != nil {
		t.Fatal(err)
	}
	p := checkPage(t, s, Filter{Level: "all"}, "stale", "edge", "live", "pending", "critical", "medium", "boundary")
	if p.Retention != (Retention{1, 2, 3, 4}) {
		t.Fatal("retention overrides lost")
	}
	var count int
	if err := s.db.QueryRow("SELECT count(*) FROM events WHERE resume IS NOT NULL").Scan(&count); err != nil || count != 2 {
		t.Fatal("expired context retained", count, err)
	}
	for _, messenger := range []bool{false, true} {
		if err := s.Accepted("pending", messenger); err != nil {
			t.Fatal(err)
		}
		if err := s.Prune(now); err != nil {
			t.Fatal(err)
		}
		if exists, err := s.Exists("pending"); err != nil || exists == messenger {
			t.Fatal("wrong expiry of open deliveries", messenger, err)
		}
	}
}

func TestStoreReceiptReconciliation(t *testing.T) {
	s := testStore(t, t.TempDir())
	dir := t.TempDir()
	now := time.Now().UTC().Truncate(time.Second)
	old := now.Add(-366 * 24 * time.Hour)
	id := strings.Repeat("a", 24)
	if err := s.Add(Event{ID: id, At: now, Risk: "critical", Alarm: "pending", Messenger: "pending"}, nil); err != nil {
		t.Fatal(err)
	}
	write := func(name, content string, at time.Time) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
		return path
	}
	expired := write(id+".accepted.json", "{}", old)
	recent := write("messenger-"+id+".accepted.json", "{}", now)
	other := write("not-a-receipt.accepted.json", "{}", old)
	legacy := strings.Repeat("b", 24)
	// This acceptance sorts before the matching Messenger receipt. Even
	// when it expires on first import its channel must remain accounted for.
	write(legacy+".accepted.json", "{}", old)
	open := write("messenger-"+legacy+".pending.json", fmt.Sprintf(`{"incident_id":%q,"host":"station","service":"rdp","action":"login","reason":"failed","timestamp":"2022-05-04T14:00:00+02:00","message":"private-payload","userid":"private-payload","endpoint":"private-payload","password":"private-payload"}`, legacy), old)
	broken := strings.Repeat("c", 24)
	incomplete := write(broken+".pending.json", "{", old)
	for range 2 {
		if err := s.Receipts(dir, now); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(expired); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("expired accepted file not removed")
	}
	for _, path := range []string{recent, other, open, incomplete} {
		if _, err := os.Stat(path); err != nil {
			t.Fatal("unexpected cleanup", err)
		}
	}
	p := checkPage(t, s, Filter{Level: "pending"}, legacy, broken)
	m, a := p.Items[0], p.Items[1]
	if p.Pending != 2 || m.Messenger != "pending" || m.Alarm != "accepted" || m.Route != "both" || m.Host != "station" || m.Service != "rdp" || m.Rule != "failed" ||
		!m.At.Equal(time.Date(2022, 5, 4, 12, 0, 0, 0, time.UTC)) || a.Alarm != "pending" || a.Messenger != "" || a.Host != "unbekannt" {
		t.Fatal("pending receipts lost or attributed incorrectly")
	}
	if raw, err := json.Marshal(p); err != nil || bytes.Contains(raw, []byte("private-payload")) {
		t.Fatal("private receipt fields exposed")
	}
	var data []byte
	if err := s.db.QueryRow("SELECT data FROM events WHERE id=?", legacy).Scan(&data); err != nil || bytes.Contains(data, []byte("private-payload")) {
		t.Fatal("private receipt fields saved")
	}
	item := checkPage(t, s, Filter{Level: "all"}, legacy, broken, id).Items[2]
	if item.Alarm != "accepted" || item.Messenger != "accepted" {
		t.Fatal("acceptance not reconciled")
	}
}
