// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package provider

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func openMonitor(t *testing.T, dir string) *Monitor {
	t.Helper()
	m, err := Open(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func setISE(t *testing.T, m *Monitor, enabled bool) {
	t.Helper()
	before := m.View()
	got, err := m.Set(before.Revision, "ise", enabled)
	if err != nil || got.Revision != before.Revision+1 || got.Providers[0].Enabled != enabled {
		t.Fatalf("toggle failed: %+v %v", got, err)
	}
}

func TestSettings(t *testing.T) {
	dir := t.TempDir()
	m := openMonitor(t, dir)
	view := m.View()
	if view.Demo || view.IntervalSeconds != 300 || view.Revision != 1 || len(view.Providers) != len(catalog) {
		t.Fatal(view)
	}
	for _, p := range view.Providers {
		if p.Enabled || p.Status != "disabled" || p.ID == "" || p.Scope == "" || p.Name == "" || p.URL == "" {
			t.Fatal(p)
		}
	}
	raw, err := json.Marshal(view)
	if err != nil || strings.Contains(string(raw), "_at") {
		t.Fatal("reported checks before opt-in")
	}
	if _, err := m.Set(1, "https://example.org", true); err == nil {
		t.Fatal("external URL accepted")
	}
	if _, err := os.Stat(m.path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	setISE(t, m, true)
	if _, err := m.Set(1, "ise", false); err != ErrConflict {
		t.Fatal("stale revision accepted")
	}
	if view, err := m.Set(2, "ise", true); err != nil || view.Revision != 2 {
		t.Fatal("idempotent update", err)
	}
	info, err := os.Stat(m.path)
	if err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
		t.Fatal(info, err)
	}
	reloaded := openMonitor(t, dir)
	if v := reloaded.View(); v.Revision != 2 || !v.Providers[0].Enabled || v.Providers[0].Status != "unknown" || v.Providers[1].Enabled {
		t.Fatal(v)
	}
	setISE(t, reloaded, false)
	if got := openMonitor(t, dir).View().Providers[0]; got.Enabled || got.Status != "disabled" {
		t.Fatal(got)
	}
}

func TestInvalidSettingsFailClosed(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "providers.json")
	for _, raw := range []string{
		`{}`, `{"revision":-1,"enabled":{}}`, `{"revision":1,"enabled":null}`,
		`{"revision":2,"enabled":{"ise":{"state":"clear"},"ise":{"state":"pending"}}}`,
		`{"revision":2,"enabled":{"https://example.org":{"state":"clear"}}}`,
		`{"revision":2,"enabled":{"divera":{"state":"paused"}}}`,
		`{"revision":2,"enabled":{"ise":{"state":"escalated"}}}`,
		`{"revision":2,"enabled":{"ise":{"state":"clear","since":"2026-01-01T10:00:00Z"}}}`,
		`{"revision":2,"enabled":{},"url":"https://example.org"}`,
		strings.Repeat(" ", 8192) + `{"revision":1,"enabled":{}}`,
	} {
		if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		if m, err := Open(dir, false); err == nil || m != nil {
			t.Fatal("accepted invalid settings")
		}
	}
	if runtime.GOOS != "windows" {
		if err := os.WriteFile(path, []byte(`{"revision":1,"enabled":{"ise":{"state":"clear"}}}`), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(path, 0644); err != nil {
			t.Fatal(err)
		}
		if _, err := Open(dir, false); err == nil {
			t.Fatal("accepted public file")
		}
		target := path + ".real"
		if err := os.Chmod(path, 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(path, target); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, path); err != nil {
			t.Fatal(err)
		}
		if _, err := Open(dir, false); err == nil {
			t.Fatal("accepted symlink")
		}
	}
}

func TestIncidentTransitionsAcrossRestarts(t *testing.T) {
	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		m := openMonitor(t, dir)
		setISE(t, m, true)
		record := func(status, want string) {
			t.Helper()
			w := m.items["ise"]
			prev := w.view.UpdatedAt
			var err error
			if status == "unknown" {
				err = errFeed
			}
			change, send := m.record(t.Context(), w, w.changed, report{status, []string{"Example component"}}, err, 10*time.Minute)
			if send != (want != "") || send && (change.ID != "ise" || change.Name != "iSE" || change.Status != want || change.At.IsZero()) {
				t.Fatalf("status %s, got %+v, send %v", status, change, send)
			}
			v := m.View()
			p := v.Providers[0]
			if v.Revision != 2 || p.Status != status || p.CheckedAt.IsZero() || p.Failed != (err != nil) {
				t.Fatal(v)
			}
			if err != nil {
				if !p.UpdatedAt.Equal(prev) || len(p.Affected) > 0 {
					t.Fatal("failed check replaced last success or shows stale details", p)
				}
				return
			}
			p.Affected[0] = "changed"
			if !p.CheckedAt.Equal(p.UpdatedAt) || m.View().Providers[0].Affected[0] != "Example component" {
				t.Fatal(p)
			}
		}

		record("unknown", "")
		record("maintenance", "")
		record("operational", "")
		record("degraded", "degraded")
		time.Sleep(5 * time.Minute)
		record("outage", "")
		m = openMonitor(t, dir)
		time.Sleep(5 * time.Minute)
		record("unknown", "")
		time.Sleep(5 * time.Minute)
		m = openMonitor(t, dir)
		record("outage", "")
		time.Sleep(10 * time.Minute)
		record("maintenance", "")
		time.Sleep(5 * time.Minute)
		record("degraded", "")
		m = openMonitor(t, dir)
		time.Sleep(10*time.Minute - time.Second)
		record("degraded", "")
		time.Sleep(time.Second)
		record("outage", "escalated")
		m = openMonitor(t, dir)
		record("outage", "")
		record("maintenance", "")
		record("unknown", "")
		time.Sleep(10 * time.Minute)
		record("degraded", "")
		record("operational", "operational")
		m = openMonitor(t, dir)
		record("operational", "")
		record("outage", "outage")
		record("operational", "operational")
		raw, err := os.ReadFile(m.path)
		if err != nil || strings.Contains(string(raw), "Example component") {
			t.Fatal("unexpected persistent feed data", err)
		}
	})
}

func TestStaleOrUncommittedResultsCannotNotify(t *testing.T) {
	m := openMonitor(t, t.TempDir())
	setISE(t, m, true)
	w := m.items["ise"]
	stale := w.changed
	setISE(t, m, false)
	setISE(t, m, true)
	if _, send := m.record(t.Context(), w, stale, report{status: "outage"}, nil, interval); send || !w.view.CheckedAt.IsZero() {
		t.Fatal("stale result used")
	}
	if err := os.Remove(m.path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(m.path, 0700); err != nil {
		t.Fatal(err)
	}
	if _, send := m.record(t.Context(), w, w.changed, report{status: "outage"}, nil, interval); send || !w.view.Failed || m.cfg.Enabled["ise"].State != "clear" {
		t.Fatal("incident marker not committed")
	}
	if _, err := m.Set(m.View().Revision, "groupalarm", true); err == nil || m.items["groupalarm"].view.Enabled {
		t.Fatal("configured provider despite write failure")
	}
}

func TestDemo(t *testing.T) {
	dir := t.TempDir()
	m, err := Open(dir, true)
	if err != nil || !m.View().Demo || m.View().Providers[0].Status != "degraded" {
		t.Fatal(err)
	}
	m.client.Transport = roundTripFunc(func(*http.Request) (*http.Response, error) {
		t.Error("network request in demo")
		return nil, errFeed
	})
	m.Run(t.Context(), nil, nil)
	if _, err := m.Set(1, "ise", false); err == nil {
		t.Fatal("mutable demo")
	}
	if _, err := os.Stat(m.path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
}

func TestPollingAndCancellation(t *testing.T) {
	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		m := openMonitor(t, dir)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		var requests, notifications atomic.Int32
		var canceled bool
		m.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if r.Host != "ise-online.statuspage.io" {
				t.Errorf("unexpected request to %s", r.Host)
				return nil, errFeed
			}
			switch requests.Add(1) {
			case 1:
				<-r.Context().Done()
				canceled = errors.Is(r.Context().Err(), context.Canceled)
			case 2:
				time.Sleep(2 * time.Second)
			}
			return response("application/json", `{"page":{"url":"https://ise-online.statuspage.io"},"status":{"indicator":"minor"}}`), nil
		})
		go m.Run(ctx, func(c context.Context, ch Change) {
			want := "degraded"
			if notifications.Add(1) == 2 {
				want = "escalated"
			}
			if c.Err() != nil || ch.Status != want || m.View().Providers[0].Status != "degraded" {
				t.Error("notification did not match view", ch)
			}
		}, nil)
		check := func(wantRequests, wantNotifications int32) {
			t.Helper()
			synctest.Wait()
			if requests.Load() != wantRequests || notifications.Load() != wantNotifications {
				t.Fatalf("requests %d, notifications %d", requests.Load(), notifications.Load())
			}
		}
		time.Sleep(10 * time.Minute)
		check(0, 0)
		setISE(t, m, true)
		check(1, 0)
		setISE(t, m, false)
		check(1, 0)
		if !canceled || m.View().Providers[0].Status != "disabled" {
			t.Fatal("request not canceled")
		}
		setISE(t, m, true)
		check(2, 0)
		time.Sleep(2 * time.Second)
		check(2, 1)
		time.Sleep(299 * time.Second)
		check(2, 1)
		time.Sleep(time.Second)
		check(3, 2)
		time.Sleep(5 * time.Minute)
		check(4, 2)
		setISE(t, m, false)
		time.Sleep(10 * time.Minute)
		check(4, 2)
		cancel()
		check(4, 2)
	})
}

func TestPollingUsesLiveDelayOnlyOnFreshConfirmation(t *testing.T) {
	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		m := openMonitor(t, dir)
		setISE(t, m, true)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		start := time.Now()
		changes := make(chan Change, 5)
		m.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if time.Since(start) == 10*time.Minute {
				return nil, errFeed
			}
			return response("application/json", `{"page":{"url":"https://ise-online.statuspage.io"},"status":{"indicator":"critical"}}`), nil
		})
		go m.Run(ctx, func(_ context.Context, c Change) { changes <- c }, func() time.Duration {
			if time.Since(start) < 10*time.Minute {
				return 10 * time.Minute
			}
			return 5 * time.Minute
		})
		synctest.Wait()
		if len(changes) != 1 || (<-changes).Status != "outage" {
			t.Fatal("expected one initial warning")
		}
		time.Sleep(20*time.Minute - time.Second)
		synctest.Wait()
		if len(changes) != 0 {
			t.Fatal("alarm before uninterrupted confirmation")
		}
		time.Sleep(time.Second)
		synctest.Wait()
		if len(changes) != 1 || (<-changes).Status != "escalated" {
			t.Fatal("missing confirmation with updated delay")
		}
	})
}
