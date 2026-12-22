// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package source

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"feuerwache.local/monitor/internal/event"
)

const appLine = `{"id":"app-1","time":"2026-01-02T03:04:05Z","service":"php","action":"export","user":"u-1","success":true}`

func readApp(t *testing.T, kind string, lines ...string) []event.Record {
	t.Helper()
	var got []event.Record
	watch := ApplicationStream(kind, strings.NewReader(strings.Join(lines, "\n")))
	err := watch(context.Background(), "", func(cursor string, r *event.Record) error {
		if cursor != "" || r == nil {
			t.Fatal("expected an event without a cursor")
		}
		got = append(got, *r)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestApplicationJSON(t *testing.T) {
	got := readApp(t, "json", appLine,
		`{"id":"e:2","time":"2026-01-02T04:04:05+01:00","service":"portal.js","action":"admin_login","user":"Müller","ip":"::ffff:192.0.2.3","scope":"API-1","success":false}`)
	if len(got) != 2 || !got[0].Success || got[0].ID != "app-1" || got[0].User != "u-1" ||
		got[0].Action != "export" || got[0].Service != "php" || got[1].Success || got[1].User != "Müller" ||
		got[1].IP != "192.0.2.3" || got[1].Scope != "API-1" || !got[0].Time.Equal(got[1].Time) {
		t.Fatalf("unexpected events: %+v", got)
	}
}

func TestApplicationRejectsInvalidInput(t *testing.T) {
	prefix := strings.TrimSuffix(appLine, `,"success":true}`)
	for _, line := range []string{
		" ", "null", "[]", "{}", appLine + "{}", appLine + `secret`, prefix + "}",
		prefix + `,"success":null}`, prefix + `,"success":"true"}`, prefix + `,"Success":false}`,
		prefix + `,"success":false,"success":true}`, prefix + `,"success":true,"secret":"value"}`,
		prefix + `,"success":true,"ip":"invalid"}`, prefix + `,"success":true,"scope":"path/private"}`,
		strings.Replace(appLine, "app-1", "bad id", 1), strings.Replace(appLine, "php", "PHP", 1),
		strings.Replace(appLine, "export", "bad action", 1), strings.Replace(appLine, "u-1", "", 1),
		strings.Replace(appLine, "u-1", `secret\n`, 1), strings.Replace(appLine, "u-1", strings.Repeat("ü", 257), 1),
		strings.Replace(appLine, "u-1", "\xff", 1), strings.Replace(appLine, "2026", "secret", 1),
		strings.Repeat("secret", 200000),
	} {
		watch := ApplicationStream("json", strings.NewReader(line))
		err := watch(context.Background(), "", func(string, *event.Record) error {
			t.Fatal("invalid input emitted")
			return nil
		})
		if err == nil || strings.Contains(err.Error(), "secret") {
			t.Fatal("expected a sanitized error")
		}
	}
}

func TestKeycloakEvents(t *testing.T) {
	const admin = `{"time":1760000000000,"resourceType":"CLIENT_ROLE_MAPPING","operationType":"CREATE","realmId":"realm-1","authDetails":{"userId":"admin-1","ipAddress":"192.0.2.7"},"resourcePath":"users/secret","representation":"secret"}`
	got := readApp(t, "keycloak",
		`{"time":1760000000000,"type":"LOGOUT"}`,
		`{"time":1760000000000,"operationType":"ACTION","resourceType":"CUSTOM"}`,
		`{"time":1760000000123,"type":"LOGIN","id":"secret","userId":"u-1","ipAddress":"2001:db8::1","realmId":"realm-1","details":{"username":"secret"}}`,
		`{"time":1760000000123,"type":"LOGIN_ERROR","details":{"username":"secret"}}`,
		admin, strings.Replace(admin, "secret\"}", "other\"}", 1),
		`{"time":1760000000123,"resourceType":"CLIENT","operationType":"UPDATE","authDetails":{"userId":"admin-2"},"error":"secret"}`,
		`{"time":1760000000123,"type":"LOGIN","userId":"secret text"}`,
	)
	if len(got) != 6 || got[0].Action != "login" || !got[0].Success || got[0].User != "u-1" ||
		got[0].IP != "2001:db8::1" || !got[0].Time.Equal(time.UnixMilli(1760000000123)) ||
		got[1].Action != "login" || got[1].Success || got[1].User != "" ||
		got[2].Action != "role_assign" || !got[2].Success || got[2].User != "admin-1" ||
		got[2].IP != "192.0.2.7" || got[2].Scope != "realm-1" || got[2].ID != got[3].ID ||
		got[4].Success || got[4].Action != "client_update" || got[5].User != "" {
		t.Fatal("incorrect native Keycloak mapping")
	}
	for _, r := range got {
		b, err := json.Marshal(r)
		if err != nil || strings.Contains(string(b), "secret") || r.Service != "keycloak" || !appID.MatchString(r.ID) {
			t.Fatal("invalid or unsanitized Keycloak event")
		}
	}
}

func TestKeycloakAdminActions(t *testing.T) {
	for _, tc := range []struct{ resource, op, action string }{
		{"REALM_ROLE_MAPPING", "CREATE", "role_assign"}, {"REALM_ROLE_MAPPING", "DELETE", "role_revoke"},
		{"CLIENT_ROLE_MAPPING", "DELETE", "role_revoke"}, {"CLIENT", "CREATE", "client_create"},
		{"CLIENT", "DELETE", "client_delete"}, {"REALM", "UPDATE", "realm_update"},
		{"USER", "CREATE", "user_create"}, {"USER", "UPDATE", "user_update"}, {"USER", "DELETE", "user_delete"},
	} {
		line := fmt.Sprintf(`{"time":1760000000000,"resourceType":%q,"operationType":%q,"authDetails":{"userId":"actor"}}`, tc.resource, tc.op)
		got := readApp(t, "keycloak", line)
		if len(got) != 1 || got[0].Action != tc.action || got[0].User != "actor" {
			t.Errorf("incorrect action for %s / %s", tc.resource, tc.op)
		}
	}
}

func TestApplicationStopsOnFailure(t *testing.T) {
	sentinel := errors.New("delivery failed")
	calls := 0
	emit := func(string, *event.Record) error { calls++; return sentinel }
	watch := ApplicationStream("json", strings.NewReader(appLine+"\n"+appLine))
	if err := watch(context.Background(), "", emit); !errors.Is(err, sentinel) || calls != 1 {
		t.Fatal("read past a failed delivery")
	}
	for _, tc := range []struct{ kind, cursor, input string }{
		{"json", "cursor", appLine}, {"other", "", appLine}, {"keycloak", "", "[]"},
		{"keycloak", "", `{"type":"LOGIN","time":"secret"}`},
		{"keycloak", "", `{"type":"LOGIN","time":1711111111111,"operationType":"UPDATE","resourceType":"USER"}`},
	} {
		err := ApplicationStream(tc.kind, strings.NewReader(tc.input))(context.Background(), tc.cursor, emit)
		if err == nil || calls != 1 || strings.Contains(err.Error(), "secret") {
			t.Fatal("invalid input accepted or sensitive error")
		}
	}
}

func TestApplicationCancel(t *testing.T) {
	r, w := io.Pipe()
	defer w.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- ApplicationStream("json", r)(ctx, "", nil) }()
	if _, err := w.Write([]byte("{")); err != nil {
		t.Fatal(err)
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("blocked on canceled stream")
	}
}
