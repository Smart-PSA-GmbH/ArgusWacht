// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package monitor

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"feuerwache.local/monitor/internal/event"
	"feuerwache.local/monitor/internal/flow"
	"feuerwache.local/monitor/internal/policy"
	"feuerwache.local/monitor/internal/source"
)

func TestFailedSSHJournalWarnings(t *testing.T) {
	for _, mode := range []string{"manual", "adaptive"} {
		t.Run(mode, func(t *testing.T) {
			h := testHosts["host"]
			h.Detection = mode
			hosts := policy.Hosts{h.Name: h}
			var alarms, warnings []flow.Alert
			cfg := &fakeSettings{send: captureAlerts(&alarms), messenger: captureAlerts(&warnings)}
			var log bytes.Buffer
			m, err := New(hosts, slog.New(slog.NewJSONHandler(&log, nil)), t.TempDir(), cfg, nil)
			if err != nil {
				t.Fatal(err)
			}
			start := time.Now().UTC().Add(-30 * time.Second)
			var rows strings.Builder
			for i := range 5 {
				fmt.Fprintf(&rows, `{"__CURSOR":"s=%d","__REALTIME_TIMESTAMP":"%d","_UID":"0","_COMM":"sshd-session","MESSAGE":"Failed password for invalid user ops from 192.0.2.1 port %d ssh2"}`+"\n", i+1, start.Add(time.Duration(i)*time.Second).UnixMicro(), 48001+i)
			}
			run := func(_ context.Context, command string) ([]byte, error) {
				if strings.Contains(command, "--output-fields=_UID ") {
					return []byte(`{"__CURSOR":"s=0"}`), nil
				}
				return []byte(rows.String()), nil
			}
			for pass := range 2 {
				n := 0
				_, err = source.PollRemote(t.Context(), "linux", "s=0", func(_ string, e *event.Record) error {
					if e == nil {
						return nil
					}
					n++
					if err := m.Process(t.Context(), h.Name, *e); err != nil {
						return err
					}
					want := 0
					if pass > 0 || n >= 3 {
						want = 1
					}
					if len(alarms) != 0 || len(warnings) != want {
						t.Fatalf("pass %d event %d: %d warnings %d alarms", pass, n, len(warnings), len(alarms))
					}
					return nil
				}, run)
				if err != nil || n != 5 {
					t.Fatalf("read %d events: %v", n, err)
				}
			}
			checkWarning(t, warnings[0], "repeated_login_failures")
			if !strings.Contains(log.String(), `"risk":"medium"`) || !strings.Contains(log.String(), `"failed_attempts":3`) || strings.Contains(log.String(), `"previous_failures"`) {
				t.Fatal(log.String())
			}
			if v := m.store.View(func() policy.Hosts { return hosts }); len(v.Profiles) != 0 {
				t.Fatal("failed logins were learned")
			}
		})
	}
}

func TestLoginFailureStreaks(t *testing.T) {
	f := setup(t, nil)
	var warnings []flow.Alert
	f.cfg.messenger = captureAlerts(&warnings)
	fail := func(at int) {
		e := allowedLogin("host", at)
		e.Success = false
		f.emit("host", e)
	}
	for _, at := range []int{0, 1, 602, 603} {
		fail(at)
	}
	if len(warnings) != 0 {
		t.Fatal("counted an expired failure")
	}
	fail(604)
	fail(960)
	if len(warnings) != 1 {
		t.Fatal("expected one warning for continued failures")
	}
	fail(1204)
	if len(warnings) != 2 {
		t.Fatal("expected a fresh warning after ten minutes")
	}
	f.emit("host", allowedLogin("host", 1205))
	fail(1206)
	fail(1207)
	if len(warnings) != 2 {
		t.Fatal("success did not reset the streak")
	}
	fail(1208)
	if len(warnings) != 3 || len(f.sent) != 0 {
		t.Fatal("the previous streak suppressed a new one")
	}
}

func TestLoginFailureIsolation(t *testing.T) {
	f := setup(t, nil)
	var warnings []flow.Alert
	f.cfg.messenger = captureAlerts(&warnings)
	failed := func(host string, n int, user, ip, service, scope, action string) {
		e := example(n)
		e.Success = false
		e.User, e.IP, e.Service, e.Scope, e.Action = user, ip, service, scope, action
		f.emit(host, e)
	}
	const ip = "192.0.2.1"
	failed("host", 1, "", ip, "ssh", "", "")
	failed("host", 1, "", ip, "ssh", "", "")
	failed("host", 2, "ops", ip, "ssh", "", "")
	failed("host", 3, "", "192.0.2.2", "ssh", "", "")
	failed("host", 4, "", ip, "keycloak", "realm1", "login")
	failed("host", 5, "", ip, "keycloak", "realm2", "login")
	failed("host", 6, "", ip, "keycloak", "realm1", "login")
	f.cfg.disabled = "host/ssh"
	for i := range 4 {
		failed("host", 10+i, "", ip, "ssh", "", "")
	}
	f.cfg.disabled = ""
	for i := range 4 {
		failed("host", 20+i, "ops", ip, "keycloak", "realm1", "user_update")
	}
	failed("host", 30, "", "::ffff:192.0.2.1", "ssh", "", "")
	if len(warnings) != 0 {
		t.Fatal("unrelated attempts grouped together")
	}
	failed("host", 31, "", ip, "ssh", "", "")
	if len(warnings) != 1 {
		t.Fatal("missing username did not produce an IP-scoped warning")
	}
	for i, u := range []string{`FW\Admin`, `fw\admin`, `FW\ADMIN`} {
		failed("win", 40+i, u, ip, "rdp", "", "")
	}
	if len(warnings) != 2 || len(f.sent) != 0 {
		t.Fatal("missing case-insensitive Windows login warning")
	}
	for _, w := range warnings {
		checkWarning(t, w, "repeated_login_failures")
	}
}
