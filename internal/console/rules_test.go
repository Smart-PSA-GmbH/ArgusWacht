// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package console

import (
	"bytes"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"feuerwache.local/monitor/internal/control"
	"feuerwache.local/monitor/internal/policy"
)

func openRuleSettings(t *testing.T, path string) (*control.Control, http.Handler) {
	t.Helper()
	cfg, err := control.Open(path, nil, "", false)
	if err != nil {
		t.Fatal(err)
	}
	return cfg, Handler(nil, cfg, &Logs{}, "", adminPassword, slog.New(slog.DiscardHandler))
}

func TestRuleSettingsRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"revision":7,"cooldown":45,"disabled":[]}`), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, h := openRuleSettings(t, path)
	initial := readServerState(t, h).Config
	if initial.Revision != 7 || len(initial.Rules) == 0 || !slices.Equal(initial.Rules, policy.Rules(nil).View()) {
		t.Fatal("missing defaults on upgrade")
	}
	postGroupAlarm(t, h, `{"revision":7,"rules":{"brute_force":{"route":"both","threshold":15},"ssh_key":{"route":"messenger"}}}`, 200)
	postGroupAlarm(t, h, `{"revision":7,"rules":{"ssh_key":{"route":"local"}}}`, 409)
	// The warning threshold exceeds the factory alarm threshold but is valid
	// against the changed alarm threshold.
	postGroupAlarm(t, h, `{"revision":8,"rules":{"repeated_login_failures":{"route":"local","threshold":12}}}`, 200)
	postGroupAlarm(t, h, `{"revision":9,"rules":{"ssh_key":{"route":"alarm"},"brute_force":{"route":"alarm","threshold":12}}}`, 422)
	before := cfg.Rules()
	before["ssh_key"] = policy.RuleSetting{Route: "both"}
	if cfg.Rules().Get("ssh_key").Route != "messenger" {
		t.Fatal("caller mutated the live rule snapshot")
	}
	cfg, h = openRuleSettings(t, path)
	view := readServerState(t, h).Config
	rules := cfg.Rules()
	if len(rules) != 3 || rules.Get("ssh_key").Route != "messenger" || rules.Get("brute_force") != (policy.RuleSetting{Route: "both", Threshold: 15}) || rules.Get("repeated_login_failures").Threshold != 12 || view.Revision != 9 || view.Cooldown != 45 || !slices.Equal(view.Rules, rules.View()) {
		t.Fatal("partial update lost unrelated settings or invalid change committed")
	}
	postGroupAlarm(t, h, `{"revision":9,"rules":{"repeated_login_failures":{"route":"messenger","threshold":3},"brute_force":{"route":"alarm","threshold":10},"ssh_key":{"route":"local"}}}`, 200)
	data, err := os.ReadFile(path)
	if err != nil || bytes.Contains(data, []byte(`"rules"`)) || len(cfg.Rules()) != 0 || !slices.Equal(cfg.View().Rules, initial.Rules) {
		t.Fatal("reset retained overrides")
	}
}

func TestRulePatchGuards(t *testing.T) {
	h, _ := dashboard(t, false, adminPassword, "")
	for _, bad := range []string{
		`null`, `[]`, `{"bad":{"route":"local"}}`, `{"sudo_failures":null}`,
		`{"ssh_key":{"route":null}}`, `{"ssh_key":{"route":"alarm","threshold":0}}`,
		`{"ssh_key":{"route":"local","title":"forged"}}`, `{"ssh_key":{"Route":"alarm"}}`,
		`{"brute_force":{"route":"alarm"}}`, `{"brute_force":{"route":"alarm","threshold":null}}`,
		`{"sudo_failures":{"route":"both","threshold":1.5}}`,
		`{"server_unavailable":{"route":"messenger"}}`,
		`{"service_unavailable":{"route":"alarm","threshold":null}}`,
		`{"web_escalation":{"route":"both","threshold":1.5}}`,
		`{"web_recovered":{"route":"local","threshold":0}}`,
		`{"server_escalation":{"route":"both","threshold_unit":"Sekunden","threshold":5}}`,
		`{"ssh_key":{"route":"local","rou\u0074e":"both"}}`,
		`{"ban":{"route":"local"},"ban":{"route":"alarm"}}`,
	} {
		postGroupAlarm(t, h, `{"revision":1,"rules":`+bad+`}`, 400)
	}
	for _, bad := range []string{
		`{"ssh_key":{"route":"invalid"}}`, `{"sudo_failures":{"route":"both","threshold":0}}`,
		`{"repeated_login_failures":{"route":"local","threshold":10}}`,
		`{"brute_force":{"route":"alarm","threshold":101}}`,
		`{"server_unavailable":{"route":"alarm","threshold":59}}`,
		`{"service_unavailable":{"route":"local","threshold":-1}}`,
		`{"service_escalation":{"route":"messenger","threshold":0}}`,
		`{"web_escalation":{"route":"alarm","threshold":1441}}`,
	} {
		postGroupAlarm(t, h, `{"revision":1,"rules":`+bad+`}`, 422)
	}
	if readServerState(t, h).Config.Revision != 1 {
		t.Fatal("invalid changes advanced revision")
	}
}

func TestOutageRuleUpgradeAndSave(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	const legacy = `{"revision":7,"cooldown":45,"disabled":[],"rules":{"web_unavailable":{"route":"both"},"web_recovered":{"route":"messenger"}}}`
	if err := os.WriteFile(path, []byte(legacy), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, h := openRuleSettings(t, path)
	if cfg.Rules().Get("web_unavailable") != (policy.RuleSetting{Route: "both"}) || cfg.Rules().Get("web_recovered").Route != "messenger" {
		t.Fatal("lost custom web routes while upgrading")
	}
	postGroupAlarm(t, h, `{"revision":7,"rules":{
		"server_unavailable":{"route":"messenger","threshold":180},
		"server_escalation":{"route":"both","threshold":15},
		"service_unavailable":{"route":"local","threshold":0},
		"service_escalation":{"route":"alarm","threshold":8},
		"web_unavailable":{"route":"messenger","threshold":20},
		"web_escalation":{"route":"local","threshold":4}
	}}`, 200)
	before := cfg.Rules()
	cfg, h = openRuleSettings(t, path)
	if len(before) != 7 || cfg.Rules().Get("service_unavailable") != (policy.RuleSetting{Route: "local"}) ||
		cfg.Rules().Get("service_escalation").Threshold != 8 || !slices.Equal(before.View(), readServerState(t, h).Config.Rules) {
		t.Fatal("lost outage thresholds or routes after restart")
	}
	postGroupAlarm(t, h, `{"revision":8,"rules":{"service_unavailable":{"route":"messenger","threshold":0},"web_unavailable":{"route":"messenger","threshold":0}}}`, 200)
	cfg, _ = openRuleSettings(t, path)
	if len(cfg.Rules()) != 5 || cfg.Rules().Get("web_unavailable") != (policy.RuleSetting{Route: "messenger"}) {
		t.Fatal("reset did not restore immediate notification")
	}
}
