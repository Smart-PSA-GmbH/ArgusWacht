// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package monitor

import (
	"feuerwache.local/monitor/internal/flow"
	"feuerwache.local/monitor/internal/policy"
	"strings"
	"testing"
)

type testRules struct {
	*fakeSettings
	rules policy.Rules
}

func (c testRules) Rules() policy.Rules { return c.rules }

func TestSSHAndSudoRoutes(t *testing.T) {
	for _, route := range []string{"local", "messenger", "alarm", "both"} {
		t.Run(route, func(t *testing.T) {
			var alarms, warnings []flow.Alert
			cfg := testRules{&fakeSettings{send: captureAlerts(&alarms), messenger: captureAlerts(&warnings)}, policy.Rules{"sudo_failures": {Route: route, Threshold: 3}}}
			m, err := New(testHosts, logger, t.TempDir(), cfg, nil)
			if err != nil {
				t.Fatal(err)
			}
			const session = "0123456789abcdef0123456789abcdef:a:3"
			const key = "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
			emit := func(id int, ok bool, n int, sid string) {
				t.Helper()
				e := allowedLogin("host", id)
				e.Session = sid
				e.SSHKey = key
				if !ok {
					e.SSHKey = ""
					e.Success = false
					e.Action = "sudo_failure"
					e.IP = ""
					e.SudoFailures = n
				}
				if err := m.Process(t.Context(), "host", e); err != nil {
					t.Fatal(err)
				}
			}
			emit(1, true, 0, session)
			emit(2, false, 4, session+"1")
			emit(3, false, 2, session)
			emit(3, false, 2, session)
			if len(alarms)+len(warnings) != 0 {
				t.Fatal("wrong session or duplicate counted")
			}
			emit(4, false, 1, session)
			emit(5, false, 3, session)
			if (len(alarms) == 1) != (route == "alarm" || route == "both") || (len(warnings) == 1) != (route == "messenger" || route == "both") || len(alarms) > 1 || len(warnings) > 1 {
				t.Fatalf("%d alarms, %d warnings", len(alarms), len(warnings))
			}
			for _, a := range append(alarms, warnings...) {
				if a.Reason != "sudo_failures" || strings.Contains(a.Message, key) || strings.Contains(a.Message, "ops") || strings.Contains(a.Message, "erfolgreich") {
					t.Fatal("wrong sudo payload")
				}
			}
		})
	}
}
