// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package monitor

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"

	"feuerwache.local/monitor/internal/flow"
	"feuerwache.local/monitor/internal/policy"
)

func captureAlerts(out *[]flow.Alert) func(context.Context, flow.Alert) error {
	return func(_ context.Context, a flow.Alert) error {
		*out = append(*out, a)
		return nil
	}
}

func checkWarning(t *testing.T, a flow.Alert, reason string) {
	t.Helper()
	data, err := json.Marshal(a.Payload())
	var got map[string]string
	want := map[string]string{
		"type": flow.WarningType, "reason": reason, "message": a.Message, "incident_id": a.IncidentID,
		"host": a.Host, "platform": a.Platform, "service": a.Service, "action": a.Action, "timestamp": a.Timestamp,
	}
	if err != nil || json.Unmarshal(data, &got) != nil || !maps.Equal(got, want) || a.IncidentID == "" || a.Message == "" {
		t.Fatalf("unexpected Messenger payload: %s (%v)", data, err)
	}
	for _, s := range []string{"ops", "admin", "10.1.1.1", "192.0.2.1", "private-realm", "private-id", "duty"} {
		if strings.Contains(strings.ToLower(string(data)), s) {
			t.Fatalf("private value %q in warning", s)
		}
	}
}

func TestMessengerIncompleteEventAndCooldown(t *testing.T) {
	f := setup(t, nil)
	var warnings []flow.Alert
	f.cfg.messenger = captureAlerts(&warnings)
	failed := example(1)
	failed.Success = false
	f.emit("host", failed)
	if len(warnings)+len(f.sent) != 0 {
		t.Fatal("ordinary failed login triggered a notification")
	}

	missingIP := example(2)
	missingIP.IP = ""
	f.emit("host", missingIP)
	f.emit("host", missingIP)
	unknown := example(3)
	unknown.ID, unknown.User, unknown.Service, unknown.Action, unknown.Scope = "private-id", "", "keycloak", "login", "private-realm"
	f.emit("host", unknown)
	again := example(301)
	again.IP = ""
	f.emit("host", again)
	if len(f.sent) != 0 || len(warnings) != 2 {
		t.Fatalf("alarms %d, warnings %d", len(f.sent), len(warnings))
	}
	checkWarning(t, warnings[0], string(policy.MissingIP))
	checkWarning(t, warnings[1], string(policy.MissingAccount))
	again = example(302)
	again.IP = ""
	f.emit("host", again)
	if len(f.sent) != 0 || len(warnings) != 3 || warnings[2].IncidentID == warnings[0].IncidentID {
		t.Fatal("warning cooldown did not expire after 300 seconds")
	}
}

func TestMessengerBanAndGrantViolation(t *testing.T) {
	f := setup(t, nil)
	var warnings []flow.Alert
	f.cfg.messenger = captureAlerts(&warnings)
	ban := example(1)
	ban.Service, ban.Action, ban.IP, ban.User = "ipban", "ban", "::ffff:10.1.1.1", ""
	f.emit("win", ban)
	f.emit("host", allowedLogin("host", 2))
	f.emit("host", allowedLogin("host", 3))
	if len(warnings) != 1 || len(f.sent) != 0 {
		t.Fatal("expected one warning for allowed access from a blocked address")
	}
	checkWarning(t, warnings[0], "access_after_ban")
	violation := allowedLogin("host", 4)
	violation.User = "denied-admin"
	f.emit("host", violation)
	if len(warnings) != 1 || len(f.sent) != 1 || f.sent[0].Reason != string(policy.UnknownAccount) || f.sent[0].Type != "IT-Sicherheitsalarm" {
		t.Fatal("blocked address masked a grant violation or caused duplicate delivery")
	}
}

func TestEndpointsDoNotSubstituteForEachOther(t *testing.T) {
	f := setup(t, nil)
	missing := example(1)
	missing.IP = ""
	f.emit("host", missing)
	if len(f.sent) != 0 || !strings.Contains(f.log.String(), "GroupAlarm-Messenger-Vorschau") {
		t.Fatal("disabled Messenger should preview only")
	}
	var warnings []flow.Alert
	f.cfg.messenger = captureAlerts(&warnings)
	f.cfg.send = nil
	f.emit("host", example(2))
	if len(warnings) != 0 || !strings.Contains(f.log.String(), "GroupAlarm-Vorschau") {
		t.Fatal("disabled alarm must not fall back to Messenger")
	}
	missing.ID, missing.Time = "3", example(3).Time
	f.emit("host", missing)
	if len(warnings) != 1 {
		t.Fatal("preview suppressed first live warning")
	}
	checkWarning(t, warnings[0], string(policy.MissingIP))
}

type longContextScorer struct{ history []string }

func (*longContextScorer) Name() string     { return "test" }
func (*longContextScorer) ContextSize() int { return 4 }
func (s *longContextScorer) Score(history []string, next string) (float64, bool) {
	s.history = slices.Clone(history)
	return 0.01, len(history) == s.ContextSize() && next == "ssh.login.ok"
}

func TestMessengerSequenceContextAndReplay(t *testing.T) {
	var alarms, warnings []flow.Alert
	cfg := &fakeSettings{send: captureAlerts(&alarms), messenger: captureAlerts(&warnings)}
	dir := t.TempDir()
	for range 2 {
		scorer := new(longContextScorer)
		m, err := New(testHosts, logger, dir, cfg, scorer)
		if err != nil {
			t.Fatal(err)
		}
		for i, host := range []string{"win", "host", "win", "host", "win", "host"} {
			if err := m.Process(context.Background(), host, allowedLogin(host, i+1)); err != nil {
				t.Fatal(err)
			}
		}
		if !slices.Equal(scorer.history, []string{"ssh.login.ok", "rdp.login.ok", "ssh.login.ok", "rdp.login.ok"}) {
			t.Fatalf("unexpected context: %v", scorer.history)
		}
		if len(alarms) != 0 || len(warnings) != 1 {
			t.Fatalf("alarms %d, warnings %d after replay", len(alarms), len(warnings))
		}
		checkWarning(t, warnings[0], "unusual_sequence")
	}
}
