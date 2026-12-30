// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package console

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func TestOpenAPIV1ConsoleCoverage(t *testing.T) {
	doc := openAPIDocument()
	paths := doc["paths"].(map[string]any)
	if doc["openapi"] != "3.1.1" || doc["info"].(oas)["license"].(oas)["identifier"] != "MIT" {
		t.Fatal("expected a licensed OpenAPI 3.1.1 document")
	}
	cases := map[string]string{
		"get":      "state groupalarm incidents incidents/feedback/models pairing/events downloads/groupalarm-flow.json downloads/groupalarm-messenger-flow.json downloads/arguswacht-docker-events.service",
		"post":     "claim-owner login logout settings servers pairing",
		"get post": "users mobile providers spectrum learning learning/gpu learning/ai updates server-update incidents/feedback",
	}
	ids := map[string]bool{}
	for methods, names := range cases {
		for _, name := range strings.Fields(names) {
			path := "/api/v1/" + name
			item, ok := paths[path].(oas)
			if !ok || len(item) != len(strings.Fields(methods)) {
				t.Errorf("missing or unexpected operation for %s", path)
				continue
			}
			for _, method := range strings.Fields(methods) {
				op, ok := item[method].(oas)
				if !ok {
					t.Errorf("%s %s missing", method, path)
					continue
				}
				id, _ := op["operationId"].(string)
				tags, _ := op["tags"].([]string)
				roles, hasRoles := op["x-roles"].([]string)
				if id == "" || ids[id] || len(tags) == 0 || !hasRoles || op["summary"] == nil || op["description"] == nil || op["responses"].(oas)["200"] == nil {
					t.Errorf("incomplete or duplicate operation for %s %s", method, path)
				}
				ids[id] = true
				public := name == "claim-owner" || name == "login"
				if (len(roles) == 0) != public {
					t.Errorf("unexpected access for %s %s", method, path)
				}
				r := httptest.NewRequest(strings.ToUpper(method), "/api/"+name, nil)
				viewer := viewerMayRead(r) || name == "users" || name == "logout"
				if slices.Contains(roles, "viewer") != viewer {
					t.Errorf("unexpected viewer access for %s %s", method, path)
				}
				if r.Method == http.MethodPost {
					params, _ := op["parameters"].([]oas)
					if op["requestBody"] == nil || len(params) != 1 || params[0]["name"] != "X-Monitor" || params[0]["required"] != true {
						t.Errorf("missing request schema or marker for %s", path)
					}
				}
			}
		}
	}
}

func TestOpenAPIReferencesAndPublicFields(t *testing.T) {
	raw, err := json.Marshal(openAPIDocument())
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err = json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"training_key", "ssh_password_box", "ssh_seed", "client_der"} {
		if bytes.Contains(raw, []byte(name)) {
			t.Errorf("internal field in schema: %s", name)
		}
	}
	var walk func(any)
	walk = func(node any) {
		switch current := node.(type) {
		case map[string]any:
			if ref, ok := current["$ref"].(string); ok {
				var value any = doc
				for _, key := range strings.Split(strings.TrimPrefix(ref, "#/"), "/") {
					obj, _ := value.(map[string]any)
					value = obj[key]
				}
				if value == nil {
					t.Errorf("dangling reference %q", ref)
				}
			}
			if props, ok := current["properties"].(map[string]any); ok {
				required, _ := current["required"].([]any)
				for _, name := range required {
					if props[name.(string)] == nil {
						t.Errorf("unknown required property %q", name)
					}
				}
			}
			for _, v := range current {
				walk(v)
			}
		case []any:
			for _, v := range current {
				walk(v)
			}
		}
	}
	walk(doc)
}

func TestOpenAPINotificationContract(t *testing.T) {
	schemas := openAPIDocument()["components"].(oas)["schemas"].(oas)
	checkEnum := func(object oas, field string, required bool, values ...string) {
		t.Helper()
		properties := object["properties"].(oas)
		property, _ := properties[field].(oas)
		enum, _ := property["enum"].([]string)
		keys, _ := object["required"].([]string)
		description, _ := property["description"].(string)
		if property["type"] != "string" || !slices.Equal(enum, values) || description == "" || slices.Contains(keys, field) != required {
			t.Errorf("unexpected %s schema %v, required fields %v", field, property, keys)
		}
	}
	checkEnum(schemas["State"].(oas), "local_notifications", true, "off", "unavailable", "waiting", "ready")
	settings := schemas["SettingsChange"].(oas)
	for _, name := range []string{"Configuration", "SettingsChange"} {
		checkEnum(schemas[name].(oas), "delivery_mode", name == "Configuration", "app", "fallback", "both", "groupalarm")
	}
	fields := settings["properties"].(oas)
	for _, flag := range []string{"enabled", "messenger_enabled", "confirm_alarm", "confirm_messenger"} {
		property, _ := fields[flag].(oas)
		if property["type"] != "boolean" || property["description"] == nil {
			t.Errorf("missing GroupAlarm switch description for %s", flag)
		}
	}
	checkEnum(fields["rules"].(oas)["additionalProperties"].(oas), "route", true, "local", "messenger", "alarm", "both")
	items := schemas["Incidents"].(oas)["properties"].(oas)["items"].(oas)
	event := items["anyOf"].([]oas)[0]["items"].(oas)
	checkEnum(event, "local_alarm", false, "queued", "failed", "no_devices")
	for _, name := range []string{"ip_country", "ip_country_edition", "ip_country_current", "ip_public", "ip_asn", "ip_network", "ip_prefix", "ip_network_edition"} {
		property, _ := event["properties"].(oas)[name].(oas)
		if property["description"] == nil || slices.Contains(event["required"].([]string), name) {
			t.Errorf("missing or required IP metadata %s", name)
		}
	}
}

func TestOpenAPIAppAlarmContract(t *testing.T) {
	doc := openAPIDocument()
	op := doc["paths"].(oas)["/api/v1/app/alarm"].(oas)["post"].(oas)
	security := op["security"].([]oas)
	if len(security) != 1 || len(security[0]) != 1 || security[0]["bearerAuth"] == nil || len(op["x-token-scopes"].([]string)) != 0 {
		t.Fatal("alarm setup requires a personal app token")
	}
	if !slices.Equal(op["x-roles"].([]string), []string{"owner", "admin", "viewer"}) {
		t.Fatal("read-only devices must be able to query their alarm status")
	}
	params := op["parameters"].([]oas)
	if len(params) != 1 || params[0]["name"] != "X-Monitor" || params[0]["required"] != true {
		t.Fatal("missing X-Monitor header")
	}
	checkJSON := func(body oas, want string) {
		t.Helper()
		schema := body["content"].(oas)["application/json"].(oas)["schema"].(oas)
		if schema["$ref"] != "#/components/schemas/"+want {
			t.Fatalf("expected JSON schema %s, got %v", want, schema)
		}
	}
	checkJSON(op["requestBody"].(oas), "Empty")
	checkJSON(op["responses"].(oas)["200"].(oas), "AppAlarm")
	schemas := doc["components"].(oas)["schemas"].(oas)
	var statuses []string
	for _, variant := range schemas["AppAlarm"].(oas)["oneOf"].([]oas) {
		props := variant["properties"].(oas)
		required := variant["required"].([]string)
		id := props["device_id"].(oas)
		if variant["additionalProperties"] != false || !slices.Contains(required, "status") || !slices.Contains(required, "device_id") || id["minLength"] != 26 || id["maxLength"] != 26 {
			t.Fatal("every app alarm response must identify the current device and status")
		}
		for _, status := range props["status"].(oas)["enum"].([]string) {
			ready := status == "ready"
			if (props["alarm"] != nil) != ready || slices.Contains(required, "alarm") != ready {
				t.Fatalf("unexpected alarm ticket contract for %s", status)
			}
			statuses = append(statuses, status)
		}
	}
	slices.Sort(statuses)
	if !slices.Equal(statuses, []string{"disabled", "forbidden", "full", "paired", "ready", "unavailable"}) {
		t.Fatalf("unexpected alarm states %v", statuses)
	}
	ticket := schemas["AppAlarmTicket"].(oas)
	if ticket["properties"].(oas)["v"].(oas)["const"] != 1 || !slices.Equal(ticket["required"].([]string), []string{"v", "url", "pin", "code"}) {
		t.Fatal("incomplete v1 alarm invitation")
	}
}
