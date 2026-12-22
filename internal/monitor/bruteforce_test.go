// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package monitor

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"feuerwache.local/monitor/internal/flow"
	"feuerwache.local/monitor/internal/policy"
)

func TestBruteForceAlarmAndTakeover(t *testing.T) {
	for _, mode := range []string{"manual", "adaptive"} {
		for _, name := range []string{"host", "win"} {
			for _, failures := range []int{10, 12} {
				t.Run(fmt.Sprintf("%s/%s/%d", mode, name, failures), func(t *testing.T) {
					h := testHosts[name]
					h.Detection = mode
					var alarms, warnings []flow.Alert
					cfg := &fakeSettings{send: captureAlerts(&alarms), messenger: captureAlerts(&warnings)}
					m, err := New(policy.Hosts{name: h}, logger, t.TempDir(), cfg, nil)
					if err != nil {
						t.Fatal(err)
					}
					start := time.Now().UTC().Add(-11 * time.Minute)
					for n := 1; n <= failures+1; n++ {
						e := allowedLogin(name, n)
						e.Success = n > failures
						e.Time = start.Add(time.Duration(580+n) * time.Second)
						if n == 1 {
							e.Time = start
						}
						// On success the oldest failure has just left the counting window.
						if e.Success {
							e.Time = start.Add(601 * time.Second)
						}
						wantWarnings, wantAlarms := 0, 0
						if n >= 3 {
							wantWarnings++
						}
						if n >= 10 {
							wantAlarms++
						}
						if e.Success {
							wantAlarms++
						}
						for replay := range 2 {
							if err := m.Process(t.Context(), name, e); err != nil {
								t.Fatal(err)
							}
							if len(warnings) != wantWarnings || len(alarms) != wantAlarms {
								t.Fatalf("event %d, pass %d: %d warnings and %d alarms, want %d and %d", n, replay+1, len(warnings), len(alarms), wantWarnings, wantAlarms)
							}
						}
					}
					checkWarning(t, warnings[0], "repeated_login_failures")
					if alarms[0].Reason != "brute_force" || alarms[1].Reason != "possible_account_takeover" ||
						alarms[0].IncidentID == alarms[1].IncidentID {
						t.Fatalf("expected two distinct escalation stages: %+v", alarms)
					}
					if strings.Contains(strings.ToLower(alarms[0].Message), "erfolgreich") {
						t.Fatalf("failed attempt reported as a successful login: %s", alarms[0].Message)
					}
					for _, a := range alarms {
						if a.Type != "IT-Sicherheitsalarm" || a.Message == "" || a.UserID != a.Message ||
							strings.Contains(a.Message, "10.1.1.1") || strings.Contains(a.Message, allowedLogin(name, 1).User) {
							t.Fatalf("invalid alarm payload: %+v", a)
						}
					}
				})
			}
		}
	}
}

func TestBruteForceIsolationAndExpiry(t *testing.T) {
	for _, mode := range []string{"manual", "adaptive"} {
		t.Run(mode, func(t *testing.T) {
			h := testHosts["host"]
			h.Detection = mode
			other := h
			other.Name = "other"
			other.Allow = append([]policy.Grant(nil), h.Allow...)
			other.Allow[0].Principal = "other-duty"
			var alarms, warnings []flow.Alert
			cfg := &fakeSettings{send: captureAlerts(&alarms), messenger: captureAlerts(&warnings)}
			m, err := New(policy.Hosts{h.Name: h, other.Name: other}, logger, t.TempDir(), cfg, nil)
			if err != nil {
				t.Fatal(err)
			}
			start := time.Now().UTC().Add(-21 * time.Minute)
			emit := func(host, user, ip string, second int, success bool, wantAlarms int) {
				t.Helper()
				e := allowedLogin(host, second)
				e.User, e.IP, e.Success = user, ip, success
				e.Time = start.Add(time.Duration(second) * time.Second)
				if err := m.Process(t.Context(), host, e); err != nil {
					t.Fatal(err)
				}
				if len(alarms) != wantAlarms {
					t.Fatalf("at %ds: got %d alarms, want %d", second, len(alarms), wantAlarms)
				}
			}
			const ip = "10.1.1.1"
			emit(h.Name, "ops", ip, 0, false, 0)
			for i := range 8 {
				emit(h.Name, "ops", ip, 300+i, false, 0)
			}
			emit(other.Name, "ops", ip, 308, false, 0)
			emit(h.Name, "other-user", ip, 309, false, 0)
			emit(h.Name, "ops", "10.1.1.2", 310, false, 0)
			emit(h.Name, "ops", ip, 601, false, 0)
			emit(h.Name, "ops", ip, 602, false, 1)
			emit(other.Name, "ops", ip, 603, true, 1)
			emit(h.Name, "ops", "10.1.1.2", 604, true, 1)
			emit(h.Name, "ops", ip, 1203, true, 1)
			if alarms[0].Reason != "brute_force" || len(warnings) != 1 {
				t.Fatalf("alerts after expiry: %+v, %+v", alarms, warnings)
			}
		})
	}
}
