// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package event

import "testing"

func TestSequenceTokenResourceClasses(t *testing.T) {
	for _, tc := range []struct{ scope, class string }{
		{"private/pods/secret-name/-", "pods"},
		{"private/pods/pod-name/log", "pods"},
		{"private/secrets/pod-name/-", "secrets"},
		{"-/pods/container/exec", "exec"},
		{"-/pods/container/attach", "session"},
		{"-/pods/container/portforward", "session"},
		{"-/rolebindings/name/-", "rbac"},
		{"-/clusterrolebindings/name/-", "rbac"},
		{"private/custom-type/secrets/exec", "other"},
	} {
		for _, success := range []bool{true, false} {
			e := Record{Service: "kubernetes", Action: "get", Scope: tc.scope, Success: success}
			outcome := ".failed"
			if success {
				outcome = ".ok"
			}
			token := e.SequenceToken(true)
			if token != "kubernetes.get_"+tc.class+outcome || LegacySequenceToken(token) != "kubernetes.get"+outcome || e.SequenceToken(false) != LegacySequenceToken(token) {
				t.Fatalf("scope %q produced %q", tc.scope, token)
			}
		}
	}
	for _, scope := range []string{"", "private/secrets", "private/secrets/object/-/extra"} {
		if (Record{Service: "kubernetes", Action: "get", Scope: scope}).SequenceToken(true) != "" {
			t.Fatal("invalid Kubernetes scope was classified")
		}
	}
	e := Record{Service: "portal", Action: "get_secrets", Success: true, Scope: "private-name"}
	if token := e.SequenceToken(true); token != "portal.get_secrets.ok" || LegacySequenceToken(token) != token || e.SequenceToken(false) != token {
		t.Fatal("non-Kubernetes action changed")
	}
}
