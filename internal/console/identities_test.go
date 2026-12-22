// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package console

import (
	"strings"
	"testing"
)

func TestConfirmedIdentityAdminFormAPI(t *testing.T) {
	h, _ := dashboard(t, false, adminPassword, "")
	const body = `{"revision":1,"operation":"create","server":{"name":"station","platform":"windows","method":"collector","detection":"adaptive","allow":[],"identities":[{"service":"rdp","user":"WACHE\\user","principal":"person-1"}]}}`
	invalid := strings.Replace(body, `"identities":[{`, `"identities":[{"action":"login",`, 1)
	if w := request(h, serverPost(invalid)); w.Code != 400 {
		t.Fatal("identity accepted a grant field", w.Code)
	}
	if w := request(h, serverPost(body)); w.Code != 200 {
		t.Fatal("identity not saved", w.Code)
	}
	state := readServerState(t, h)
	for _, s := range state.Hosts {
		if s.Name != "station" {
			continue
		}
		if len(s.Identities) != 1 || s.Identities[0].Principal != "person-1" || len(s.Allow) != 0 {
			t.Fatal("wrong mapping or implicit grant")
		}
		return
	}
	t.Fatal("managed server missing from dashboard")
}
