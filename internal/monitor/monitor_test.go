// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package monitor

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"feuerwache.local/monitor/internal/event"
	"feuerwache.local/monitor/internal/flow"
	"feuerwache.local/monitor/internal/policy"
	"feuerwache.local/monitor/internal/sequence"
)

var testLAN = []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}
var testHosts = policy.Hosts{
	"host": {Name: "host", Platform: "linux", Collectors: []string{"native", "fail2ban", "keycloak"}, Allow: []policy.Grant{
		{Service: "ssh", User: "ops", Sources: testLAN, Principal: "duty"},
	}},
	"win": {Name: "win", Platform: "windows", Collectors: []string{"native", "ipban"}, Allow: []policy.Grant{
		{Service: "rdp", User: "FW\\admin", Sources: testLAN, Principal: "duty"},
	}},
}
var logger = slog.New(slog.NewJSONHandler(io.Discard, nil))

type fakeSettings struct {
	revision  int
	mode      string
	messenger func(context.Context, flow.Alert) error
	disabled  string
	send      func(context.Context, flow.Alert) error
}

func (s *fakeSettings) Enabled(host, service string) bool { return host+"/"+service != s.disabled }
func (s *fakeSettings) NotificationDelivery() (alarm, messenger func(context.Context, flow.Alert) error, cooldown time.Duration, mode string, revision int) {
	mode = s.mode
	if mode == "" {
		mode = "fallback"
		if s.send == nil && s.messenger == nil {
			mode = "app"
		}
	}
	return s.send, s.messenger, 300 * time.Second, mode, s.revision
}

func example(id int) event.Record {
	return event.Record{ID: fmt.Sprint(id), Time: time.Unix(1_750_000_000+int64(id), 0), User: "ops", IP: "192.0.2.1", Service: "ssh", Success: true}
}

func allowedLogin(host string, id int) event.Record {
	e := example(id)
	e.IP = "10.1.1.1"
	if host == "win" {
		e.Service, e.User = "rdp", "fw\\ADMIN"
	}
	return e
}

type fixture struct {
	cfg  fakeSettings
	log  bytes.Buffer
	sent []flow.Alert
	emit func(string, event.Record)
}

func setup(t *testing.T, model *sequence.Model) *fixture {
	t.Helper()
	f := new(fixture)
	f.cfg.send = func(_ context.Context, a flow.Alert) error {
		f.sent = append(f.sent, a)
		return nil
	}
	m, err := New(testHosts, slog.New(slog.NewJSONHandler(&f.log, nil)), t.TempDir(), &f.cfg, model)
	if err != nil {
		t.Fatal(err)
	}
	f.emit = func(host string, e event.Record) {
		t.Helper()
		if err := m.Process(context.Background(), host, e); err != nil {
			t.Fatal(err)
		}
	}
	return f
}

func TestDeliveryAndReview(t *testing.T) {
	f := setup(t, nil)
	failed := example(1)
	failed.Success = false
	f.emit("host", failed)
	f.emit("host", failed)
	f.emit("host", allowedLogin("host", 2))
	missingIP, missingUser := example(3), example(4)
	missingIP.IP = ""
	missingUser.User = ""
	f.emit("host", missingIP)
	f.emit("host", missingUser)
	if len(f.sent) != 0 || strings.Count(f.log.String(), `"review_only":true`) != 2 {
		t.Fatalf("unexpected handling of incomplete or permitted logins: %s", f.log.String())
	}
	f.emit("host", example(5))
	f.emit("host", example(5))
	f.emit("host", example(304)) // 299 seconds since the first violation.
	if len(f.sent) != 1 || !strings.Contains(f.log.String(), `"previous_failures":1`) {
		t.Fatalf("unexpected grouping: %s", f.log.String())
	}
	other := example(304)
	other.ID = "other-address"
	other.IP = "192.0.2.2"
	f.emit("host", other)
	f.emit("host", example(305))
	if len(f.sent) != 3 || f.sent[0].Reason != string(policy.OutsideNetwork) || f.sent[0].Action != "login" {
		t.Fatalf("unexpected alerts: %+v", f.sent)
	}
	for _, a := range f.sent {
		if a.Host != "host" || a.Type != "IT-Sicherheitsalarm" || a.UserID != a.Message || a.Serial != a.IncidentID || a.IncidentID == "" {
			t.Fatalf("invalid button mapping: %+v", a)
		}
	}
	data, err := json.Marshal(f.sent)
	if err != nil || bytes.Contains(data, []byte("ops")) || bytes.Contains(data, []byte("192.0.2.")) {
		t.Fatal("account or address in outbound JSON")
	}
}

func TestProtectionAcrossHosts(t *testing.T) {
	for _, tc := range []struct{ source, target, tool, jail string }{
		{"host", "win", "fail2ban", "sshd"},
		{"win", "host", "ipban", ""},
	} {
		t.Run(tc.tool, func(t *testing.T) {
			f := setup(t, nil)
			ban := example(1)
			ban.User, ban.IP, ban.Action, ban.Service, ban.Scope = "", "::ffff:10.1.1.1", "ban", tc.tool, tc.jail
			f.emit(tc.source, ban)
			f.emit(tc.target, allowedLogin(tc.target, 2))
			want := `"blocked_by":"` + tc.source + `"`
			if !strings.Contains(f.log.String(), want) || !strings.Contains(f.log.String(), `"review_only":true`) {
				t.Fatalf("missing cross-host warning: %s", f.log.String())
			}
			f.log.Reset()
			release := ban
			release.ID, release.Time, release.Action = "3", example(3).Time, "unban"
			f.emit(tc.source, release)
			f.emit(tc.source, ban) // Replaying the original block must not undo release.
			f.emit(tc.target, allowedLogin(tc.target, 4))
			if strings.Contains(f.log.String(), want) || len(f.sent) != 0 {
				t.Fatalf("stale block or outbound alert: %s", f.log.String())
			}
		})
	}
}

func TestDisabledAndSeparateGroups(t *testing.T) {
	f := setup(t, nil)
	f.cfg.disabled = "host/ssh"
	f.emit("host", example(1))
	if len(f.sent) != 0 || f.log.Len() != 0 {
		t.Fatal("disabled service processed a login")
	}
	f.cfg.disabled = ""
	f.emit("host", example(1))
	for _, scope := range []string{"private-realm", "other-realm"} {
		e := example(1)
		e.Service, e.Action, e.Scope = "keycloak", "user_update", scope
		f.emit("host", e)
		f.emit("host", e)
	}
	data, err := json.Marshal(f.sent)
	if err != nil || len(f.sent) != 3 || bytes.Contains(data, []byte("realm")) {
		t.Fatalf("unexpected scope grouping or disclosure: %s", data)
	}
}

func TestRareSequenceIsOnlyAHint(t *testing.T) {
	model, err := sequence.Train(strings.NewReader(strings.Repeat("ssh.login.ok ssh.login.ok\nrdp.login.ok rdp.login.ok\n", 5)))
	if err != nil {
		t.Fatal(err)
	}
	f := setup(t, model)
	f.emit("host", allowedLogin("host", 1))
	f.emit("win", allowedLogin("win", 2))
	if len(f.sent) != 0 || !strings.Contains(f.log.String(), `"sequence":"ssh.login.ok → rdp.login.ok"`) || !strings.Contains(f.log.String(), `"review_only":true`) {
		t.Fatalf("unexpected handling of rare sequence: %s", f.log.String())
	}
}

func TestReceiptSurvivesRestart(t *testing.T) {
	for _, success := range []bool{false, true} {
		dir := t.TempDir()
		attempts := 0
		send := func(ctx context.Context, a flow.Alert) error {
			attempts++
			data, err := os.ReadFile(filepath.Join(dir, a.IncidentID+".pending.json"))
			var pending flow.Alert
			if err != nil || json.Unmarshal(data, &pending) != nil || pending != a {
				t.Fatal("missing or inconsistent receipt before POST")
			}
			if !success {
				return context.DeadlineExceeded
			}
			return nil
		}
		for i := 0; i < 2; i++ {
			m, err := New(testHosts, logger, dir, &fakeSettings{send: send}, nil)
			if err != nil {
				t.Fatal(err)
			}
			if err = m.Process(context.Background(), "host", example(0)); err != nil {
				t.Fatal(err)
			}
		}
		files, err := os.ReadDir(dir)
		suffix := ".pending.json"
		if success {
			suffix = ".accepted.json"
		}
		if err != nil || attempts != 1 || len(files) != 1 || !strings.HasSuffix(files[0].Name(), suffix) {
			t.Fatalf("calls=%d files=%v error=%v", attempts, files, err)
		}
	}
}

func TestConcurrentDuplicate(t *testing.T) {
	var count atomic.Int32
	m, err := New(testHosts, logger, t.TempDir(), &fakeSettings{send: func(context.Context, flow.Alert) error {
		count.Add(1)
		return nil
	}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := m.Process(context.Background(), "host", example(42)); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()

	if count.Load() != 1 {
		t.Fatal(count.Load())
	}
}

func TestPreviewDoesNotSuppressNewLiveIncident(t *testing.T) {
	f := setup(t, nil)
	sender := f.cfg.send
	f.cfg.send = nil
	f.emit("host", example(0))
	f.cfg.send = sender
	f.emit("host", example(1))
	if len(f.sent) != 1 {
		t.Fatal("preview hid a real incident")
	}
}
