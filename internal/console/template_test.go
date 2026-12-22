// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package console

import (
	"encoding/json"
	"testing"

	"feuerwache.local/monitor/internal/flow"
)

func TestTemplateMatchesOutboundAlert(t *testing.T) {
	type step struct {
		FunctionID string
		Parameters struct {
			StaticFields struct {
				UUID      string
				Query     string
				Variables []struct {
					PathInInput string
					Required    bool
				}
				AllUsers                                         bool
				Units, Users, Labels, Scenarios, UnitExternalIDs []any
			}
		}
		Children []step
	}
	var file struct{ Graph step }
	if err := json.Unmarshal(flowTemplate, &file); err != nil {
		t.Fatal(err)
	}
	a := flow.Alert{Message: "IT-Alarm", IncidentID: "test"}.Button()
	b, _ := json.Marshal(a)
	var fields map[string]string
	if err := json.Unmarshal(b, &fields); err != nil {
		t.Fatal(err)
	}
	n := file.Graph
	for _, want := range []string{"http.trigger", "parse.json", "string.contains", "string.concat", "string.concat", "alarm.create"} {
		if n.FunctionID != want {
			t.Fatalf("expected %s, got %s", want, n.FunctionID)
		}
		cfg := n.Parameters.StaticFields
		switch want {
		case "http.trigger":
			if cfg.UUID != "" {
				t.Fatal("shared trigger ID")
			}
		case "parse.json":
			if len(cfg.Variables) == 0 {
				t.Fatal("no field mappings")
			}
			for _, v := range cfg.Variables {
				if v.Required && fields[v.PathInInput] == "" {
					t.Fatal(v.PathInInput)
				}
			}
		case "string.contains":
			if cfg.Query != a.Type || cfg.Query != "IT-Sicherheitsalarm" {
				t.Fatal(cfg.Query)
			}
		case "alarm.create":
			if cfg.AllUsers || len(cfg.Units)+len(cfg.Users)+len(cfg.Labels)+len(cfg.Scenarios)+len(cfg.UnitExternalIDs) > 0 {
				t.Fatal("preconfigured recipients")
			}
		}
		if len(n.Children) > 0 {
			n = n.Children[0]
		}
	}
}
