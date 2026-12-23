// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package policy

import (
	"encoding/json"
	"testing"
)

func TestAvailabilityRulesAndBoundaries(t *testing.T) {
	for _, prefix := range []string{"server", "service", "web", "provider"} {
		t.Run(prefix, func(t *testing.T) {
			var defaults Rules
			first, next, recovered := prefix+"_unavailable", prefix+"_escalation", prefix+"_recovered"
			after, minDelay, maxDelay, minEscalation := 0, 0, 3600, 1
			if prefix == "provider" {
				maxDelay, minEscalation = 0, 5
			}
			if prefix == "server" {
				after, minDelay = 90, 60
			}
			if defaults.Get(first) != (RuleSetting{Route: "messenger", Threshold: after}) ||
				defaults.Get(next) != (RuleSetting{Route: "alarm", Threshold: 5}) ||
				defaults.Get(recovered) != (RuleSetting{Route: "local"}) {
				t.Fatal("unexpected availability defaults")
			}
			for _, test := range []struct {
				code     string
				min, max int
			}{{first, minDelay, maxDelay}, {next, minEscalation, 1440}, {recovered, 0, 0}} {
				for _, delay := range []int{test.min - 1, test.min, test.max, test.max + 1} {
					setting := RuleSetting{Route: "both", Threshold: delay}
					r, err := defaults.With(Rules{test.code: setting})
					valid := delay >= test.min && delay <= test.max
					if (err == nil) != valid || valid && r.Get(test.code) != setting {
						t.Fatalf("unexpected result for %s threshold %d: %v", test.code, delay, err)
					}
				}
			}
		})
	}
}

func TestOutageRuleUnitsAndZeroThresholdJSON(t *testing.T) {
	for _, settings := range []Rules{nil, {"service_unavailable": {Route: "both", Threshold: 30}}} {
		for _, rule := range settings.View() {
			raw, err := json.Marshal(rule)
			if err != nil {
				t.Fatal(err)
			}
			var fields map[string]json.RawMessage
			if err := json.Unmarshal(raw, &fields); err != nil {
				t.Fatal(err)
			}
			for _, key := range []string{"threshold", "default_threshold", "min", "max"} {
				if (fields[key] != nil) != (rule.Max > 0) {
					t.Fatalf("incorrect %s visibility in %s", key, raw)
				}
			}
			switch rule.Code {
			case "service_unavailable", "web_unavailable":
				if string(fields["default_threshold"]) != "0" || string(fields["min"]) != "0" || string(fields["threshold_unit"]) != `"Sekunden"` {
					t.Fatalf("missing zero-delay default or units: %s", raw)
				}
			case "server_unavailable":
				if string(fields["threshold_unit"]) != `"Sekunden"` {
					t.Fatal("wrong server contact units")
				}
			case "service_escalation", "server_escalation", "web_escalation":
				if string(fields["threshold_unit"]) != `"Minuten"` {
					t.Fatal("wrong escalation units")
				}
			}
		}
	}
}
