// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package console

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"
)

func TestMessengerTemplateOnlySendsParsedMessage(t *testing.T) {
	type fields = map[string]any
	type step struct {
		ID                            int
		FunctionID, Name, Description string
		Parameters, RegistryFunction  fields
		Children                      []step
	}
	var file struct {
		Name, Description string
		Graph             step
	}
	decoder := json.NewDecoder(bytes.NewReader(messengerTemplate))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&file); err != nil {
		t.Fatal(err)
	}
	if file.Name != "IT-Sicherheitswarnung" || !json.Valid(messengerTemplate) {
		t.Fatal("invalid messenger template")
	}

	params := func(static, dynamic fields) fields {
		return fields{"staticFields": static, "dynamicFields": dynamic, "dynamicArrayFields": fields{}}
	}
	input := func(stepID float64, path string) fields {
		return fields{"inputFunctionID": stepID, "inputPath": path, "useFileContent": false}
	}
	var variables []any
	for _, key := range []string{"type", "message", "incident_id"} {
		variables = append(variables, fields{
			"name": key, "outputType": "string", "pathInInput": key, "pathInResult": key, "required": true,
		})
	}
	allowed := []struct {
		id                 int
		function, registry string
		parameters         fields
	}{
		{1, "http.trigger", "http.trigger", params(fields{
			"entities": []any{}, "responseBody": nil, "responseContentType": nil, "responseStatusCode": "", "uuid": "",
		}, fields{})},
		{2, "parse.json", "parse.json", params(fields{"variables": variables}, fields{"jsonInput": input(1, "body")})},
		{3, "messenger.send", "messenger.send", params(fields{"chatroomID": "", "eventID": nil}, fields{"message": input(2, "message")})},
		{-1, "end", "", fields{"staticFields": nil, "dynamicFields": nil, "dynamicArrayFields": nil}},
	}
	node := file.Graph
	for _, want := range allowed {
		if node.ID != want.id || node.FunctionID != want.function || node.RegistryFunction["id"] != want.registry {
			t.Fatalf("expected only %s at step %d", want.function, want.id)
		}
		if !reflect.DeepEqual(node.Parameters, want.parameters) {
			t.Fatalf("unexpected fields or mappings at step %d", want.id)
		}
		if want.function == "end" {
			if len(node.Children) != 0 {
				t.Fatal("action after flow end")
			}
			return
		}
		if len(node.Children) != 1 {
			t.Fatalf("missing step or extra branch after %s", want.function)
		}
		node = node.Children[0]
	}
}
