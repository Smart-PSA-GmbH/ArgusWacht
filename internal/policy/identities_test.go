// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package policy

import (
	"errors"
	"strings"
	"testing"
	"time"

	"feuerwache.local/monitor/internal/event"
)

func TestConfirmedIdentitiesAreScopedAndNeverGrantAccess(t *testing.T) {
	hosts, err := Read(strings.NewReader(`{"hosts":[
		{"name":"lin","platform":"linux","detection":"adaptive",
		 "identities":[{"service":"ssh","user":"muster","principal":"person-1"}]},
		{"name":"other","platform":"linux","detection":"adaptive"},
		{"name":"win","platform":"windows","detection":"adaptive",
		 "identities":[{"service":"rdp","user":"WEHR\\Anna","principal":"person-1"}]},
		{"name":"portal","platform":"windows","detection":"adaptive",
		 "collectors":["keycloak","json","mqtt","kubernetes"],"applications":["php","java"],
		 "identities":[
			{"service":"keycloak","user":"u1","scope":"r1","principal":"person-1"},
			{"service":"keycloak","user":"u1","scope":"r2","principal":"person-2"},
			{"service":"php","user":"muster","principal":"person-1"},
			{"service":"mqtt","user":"device","client_id":"a","principal":"person-1"},
			{"service":"mqtt","user":"device","client_id":"b","principal":"person-2"},
			{"service":"kubernetes","user":"operator","principal":"person-1"}
		 ]}
	]}`))
	if err != nil {
		t.Fatal(err)
	}
	for i, tc := range []struct{ host, service, action, user, scope, client, alias string }{
		{"lin", "ssh", "login", "muster", "", "", "person-1"},
		{"lin", "ssh", "login", "Muster", "", "", ""},
		{"other", "ssh", "login", "muster", "", "", ""},
		{"win", "rdp", "login", `wehr\ANNA`, "", "", "person-1"},
		{"win", "network", "login", `WEHR\Anna`, "", "", ""},
		{"win", "rdp", "login", `LOCAL\Anna`, "", "", ""},
		{"portal", "keycloak", "role_assign", "u1", "r1", "", "person-1"},
		{"portal", "keycloak", "login", "u1", "r2", "", "person-2"},
		{"portal", "keycloak", "login", "U1", "r1", "", ""},
		{"portal", "keycloak", "login", "u1", "", "", ""},
		{"portal", "php", "export", "muster", "", "", "person-1"},
		{"portal", "php", "export", "muster", "other", "", ""},
		{"portal", "java", "export", "muster", "", "", ""},
		{"portal", "mqtt", "subscribe", "device", "topic/#", "a", "person-1"},
		{"portal", "mqtt", "connect", "device", "", "b", "person-2"},
		{"portal", "mqtt", "connect", "device", "", "", ""},
		{"portal", "mqtt", "connect", "device", "", "other", ""},
		{"portal", "kubernetes", "get", "operator", "ns/secrets/item/-", "", "person-1"},
	} {
		h := hosts[tc.host]
		e := event.Record{Time: time.Unix(1, 0), ID: "e1", Service: tc.service, User: tc.user, Action: tc.action, Scope: tc.scope, ClientID: tc.client, Success: true}
		if result, err := h.Evaluate(e); err != nil || result != UnknownAccount {
			t.Fatalf("case %d: unexpected access result %q (%v)", i, result, err)
		}
		p := h.Principal(e)
		h.Identities = nil
		if tc.alias == "" && p != h.Principal(e) || tc.alias != "" && p != tc.alias {
			t.Fatalf("case %d: wrong principal %q", i, p)
		}
	}
}

func TestConfirmedIdentityRejectsAmbiguousOrUnusableAccounts(t *testing.T) {
	const prefix = `{"hosts":[{"name":"station","platform":"windows","detection":"adaptive","collectors":["native","keycloak","ipban","mqtt","docker","kubernetes"],`
	for _, fields := range []string{
		`"identities":[{"service":"ssh","user":"a","principal":"person"}]`,
		`"identities":[{"service":"ipban","user":"a","principal":"person"}]`,
		`"identities":[{"service":"docker","user":"a","principal":"person"}]`,
		`"identities":[{"service":"kubernetes","user":"system:anonymous","principal":"person"}]`,
		`"identities":[{"service":"rdp","user":"a","principal":"bad name"}]`,
		`"identities":[{"service":"rdp","user":" ","principal":"person"}]`,
		`"identities":[{"service":"rdp","user":"a","principal":"person","scope":"ignored"}]`,
		`"identities":[{"service":"rdp","user":"a","principal":"person","client_id":"ignored"}]`,
		`"identities":[{"service":"keycloak","user":"a","principal":"person"}]`,
		`"identities":[{"service":"mqtt","user":"a","principal":"person"}]`,
		`"identities":[{"service":"mqtt","user":"a","principal":"person","scope":"topic","client_id":"c"}]`,
		`"identities":[{"service":"rdp","user":"A","principal":"person"},{"service":"rdp","user":"a","principal":"person"}]`,
		`"identities":[{"service":"rdp","user":"A","principal":"person"},{"service":"rdp","user":"a","principal":"second"}]`,
		`"identities":[{"service":"rdp","user":"A","principal":"person"}],"allow":[{"service":"rdp","user":"a","sources":["192.0.2.0/24"],"principal":"second"}]`,
		`"identities":[{"service":"mqtt","user":"a","client_id":"device","principal":"p"}],"allow":[{"service":"mqtt","action":"subscribe","scope":"filter","user":"a","principal":"q"}]`,
		`"allow":[{"service":"keycloak","user":"u","scope":"r","action":"login","principal":"p"},{"service":"keycloak","user":"u","scope":"r","action":"role_assign","principal":"q"}]`,
	} {
		if _, err := Read(strings.NewReader(prefix + fields + `}]}`)); !errors.Is(err, ErrIdentity) {
			t.Fatalf("expected identity error for %s, got %v", fields, err)
		}
	}
	if _, err := Read(strings.NewReader(`{"hosts":[{"name":"station","platform":"linux","allow":[],"identities":[{"service":"ssh","user":"a","principal":"person"}]}]}`)); !errors.Is(err, ErrIdentity) {
		t.Fatal("manual host accepted separate identities", err)
	}
}
