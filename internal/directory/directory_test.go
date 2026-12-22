// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package directory

import (
	"bytes"
	"context"
	"encoding/pem"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-ldap/ldap/v3"
)

func write(t *testing.T, dir, file, content string) string {
	t.Helper()
	path := filepath.Join(dir, file)
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func openForTest(t *testing.T, dir, sources string) (*Directory, *bytes.Buffer) {
	t.Helper()
	var output bytes.Buffer
	d, err := Open(write(t, dir, "directory.json", `{"sources":[`+sources+`]}`), slog.New(slog.NewJSONHandler(&output, nil)))
	if err != nil {
		t.Fatal(err)
	}
	return d, &output
}

func check(t *testing.T, d *Directory, host, svc, scope, user, status, principal string) {
	t.Helper()
	got, p := d.Lookup(host, svc, scope, user)
	if got != status || p != principal {
		t.Errorf("%s/%s/%s/%s: got %q and %q, want %q and %q", host, svc, scope, user, got, p, status, principal)
	}
}

func TestSourcesAreOptIn(t *testing.T) {
	d, err := Open("", nil)
	if err != nil || d != nil {
		t.Fatal("unexpected directory")
	}
	d.Run(t.Context())
	check(t, d, "win", "rdp", "", "user", "", "")
	t.Setenv("MONITOR_TEST_PASSWORD", "fake-secret")
	dir := t.TempDir()
	for _, invalid := range []string{
		`"services":["ssh"],"ldap":{"url":"ldap://ad.example","bind_dn":"reader","password_env":"MONITOR_TEST_PASSWORD","base_dn":"dc=test","status_attribute":"state","active_value":"on","disabled_value":"off"}`,
		`"services":["keycloak"],"scope":"s","keycloak":{"url":"http://sso.example","realm":"s","client_id":"c","secret_env":"MONITOR_TEST_PASSWORD"}`,
		`"services":["keycloak"],"scope":"s","keycloak":{"url":"https://user:pass@sso.example","realm":"s","client_id":"c","secret_env":"MONITOR_TEST_PASSWORD"}`,
		`"services":["keycloak"],"keycloak":{"url":"https://sso.example","realm":"s","client_id":"c","secret_env":"MONITOR_TEST_PASSWORD"}`,
		`"services":["ssh"],"snapshot":"a.json","password":"fake-secret"`,
		`"services":["ssh","network"],"snapshot":"a.json"`,
		`"services":["ssh"],"snapshot":"a.json","snapshot":"b.json"`,
		`"services":["rdp"],"ldap":{"url":"ldaps://ad.example","bind_dn":"reader","password_env":"MONITOR_TEST_PASSWORD","base_dn":"dc=test"}`,
	} {
		path := write(t, dir, "directory.json", `{"sources":[{"name":"wache","hosts":["host"],`+invalid+`}]}`)
		if _, err := Open(path, nil); err == nil || strings.Contains(err.Error(), "fake-secret") {
			t.Errorf("validation %s: %v", invalid, err)
		}
	}
}

func TestSnapshotScopesFreshnessAndIsolation(t *testing.T) {
	dir := t.TempDir()
	d, out := openForTest(t, dir, `
	{"name":"win","hosts":["win"],"services":["network","rdp","interactive"],"snapshot":"win.json"},
	{"name":"linux","hosts":["linux"],"services":["ssh"],"snapshot":"linux.json"},
	{"name":"k8s","hosts":["kube"],"services":["kubernetes"],"snapshot":"k8s.json"}`)
	snapshot := func(file string, age time.Duration, accounts string) {
		write(t, dir, file, fmt.Sprintf(`{"generated_at":%q,"accounts":[%s]}`, time.Now().UTC().Add(-age).Format(time.RFC3339Nano), accounts))
	}
	snapshot("win.json", 0, `{"user":"WIN\\Anna","status":"disabled"}`)
	snapshot("linux.json", 0, `{"user":"Anna","status":"active","principal":"person-01"}`)
	snapshot("k8s.json", 0, `{"user":"system:serviceaccount:wache:api","status":"active"}`)
	for _, s := range d.sources {
		s.refresh(t.Context(), d.log)
	}
	check(t, d, "win", "rdp", "", `win\ANNA`, "disabled", "")
	check(t, d, "win", "interactive", "", `OTHER\Anna`, "", "")
	check(t, d, "linux", "ssh", "", "Anna", "active", "directory/snapshot/person-01")
	check(t, d, "linux", "ssh", "", "anna", "", "")
	check(t, d, "linux", "ssh", "other", "Anna", "", "")
	check(t, d, "linux", "network", "", "Anna", "", "")
	check(t, d, "win", "ssh", "", "Anna", "", "")
	check(t, d, "kube", "kubernetes", "wache/secrets/id/-", "system:serviceaccount:wache:api", "active", "")
	check(t, d, "kube", "kubernetes", "wache/secrets/id/-", "system:serviceaccount:other:api", "", "")
	for _, age := range []time.Duration{maxAge + time.Second, -time.Minute} {
		snapshot("linux.json", age, `{"user":"Anna","status":"active"}`)
		d.sources[1].refresh(t.Context(), d.log)
		check(t, d, "linux", "ssh", "", "Anna", "", "")
	}
	snapshot("win.json", 0, `{"user":"WIN\\Anna","status":"disabled"},{"user":"win\\anna","status":"active"}`)
	d.sources[0].refresh(t.Context(), d.log)
	check(t, d, "win", "rdp", "", `win\anna`, "", "")
	if !strings.Contains(out.String(), "unbekannt") || strings.Contains(out.String(), "Anna") {
		t.Fatal("missing or sensitive log")
	}
}

func TestRunCachesWithoutReadingFilesOnLookup(t *testing.T) {
	dir := t.TempDir()
	d, _ := openForTest(t, dir, `{"name":"linux","hosts":["host"],"services":["ssh"],"snapshot":"linux.json"}`)
	file := write(t, dir, "linux.json", fmt.Sprintf(`{"generated_at":%q,"accounts":[{"user":"reader","status":"active"}]}`, time.Now().UTC().Format(time.RFC3339)))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan struct{})
	go func() { d.Run(ctx); close(done) }()
	timeout := time.After(2 * time.Second)
	for {
		if result, _ := d.Lookup("host", "ssh", "", "reader"); result == "active" {
			break
		}
		select {
		case <-timeout:
			t.Fatal("initial refresh did not run")
		case <-time.After(time.Millisecond):
		}
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	check(t, d, "host", "ssh", "", "reader", "active", "")
	cancel()
	select {
	case <-done:
	case <-timeout:
		t.Fatal("did not stop")
	}
	d.sources[0].until = time.Now().Add(-time.Second)
	check(t, d, "host", "ssh", "", "reader", "", "")
}

func TestKeycloakTLSAndAllOrNothingPages(t *testing.T) {
	t.Setenv("MONITOR_TEST_SECRET", "fake-secret")
	var mode atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/auth/realms/wache/protocol/openid-connect/token":
			if r.Method != "POST" || r.PostFormValue("grant_type") != "client_credentials" || r.PostFormValue("client_secret") != "fake-secret" || r.PostFormValue("client_id") != "monitor" {
				t.Error("invalid token request")
			}
			if mode.Load() == 2 {
				http.Redirect(w, r, "/redirect", http.StatusTemporaryRedirect)
				return
			}
			fmt.Fprint(w, `{"access_token":"fake-token"}`)
		case "/auth/admin/realms/wache/users":
			if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer fake-token" || r.URL.Query().Get("briefRepresentation") != "true" {
				t.Error("invalid directory request")
			}
			switch r.URL.Query().Get("first") {
			case "0":
				fmt.Fprint(w, `[{"id":"id-A","username":"ignored","enabled":true}]`)
			case "1":
				if mode.Load() == 1 {
					http.Error(w, "fake-token", 403)
					return
				}
				fmt.Fprint(w, `[{"id":"id-B","enabled":false}]`)
			default:
				fmt.Fprint(w, `[]`)
			}
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
		}
	}))
	defer server.Close()
	dir := t.TempDir()
	write(t, dir, "ca.pem", string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})))
	d, out := openForTest(t, dir, fmt.Sprintf(`{"name":"sso","hosts":["idp","idp2"],"services":["keycloak"],"scope":"realm-id","ca_file":"ca.pem","keycloak":{"url":"%s/auth/","realm":"wache","client_id":"monitor","secret_env":"MONITOR_TEST_SECRET"}}`, server.URL))
	d.sources[0].refresh(t.Context(), d.log)
	check(t, d, "idp", "keycloak", "realm-id", "id-A", "active", "directory/keycloak/sso/id-A")
	check(t, d, "idp2", "keycloak", "realm-id", "id-B", "disabled", "directory/keycloak/sso/id-B")
	check(t, d, "idp", "keycloak", "realm-id", "ignored", "", "")
	check(t, d, "idp", "keycloak", "other", "id-A", "", "")
	for _, failure := range []int32{1, 2} {
		mode.Store(failure)
		d.sources[0].refresh(t.Context(), d.log)
		check(t, d, "idp", "keycloak", "realm-id", "id-A", "", "")
	}
	if strings.Contains(out.String(), "fake-") || strings.Contains(out.String(), server.URL) {
		t.Fatal("sensitive log")
	}
}

func TestLDAPScopedQueries(t *testing.T) {
	t.Setenv("MONITOR_TEST_PASSWORD", "fake-secret")
	d, _ := openForTest(t, t.TempDir(), `
	{"name":"ad","hosts":["win","win2"],"services":["network","rdp"],"ldap":{"url":"ldaps://ad.example","base_dn":"ou=users,dc=example","domain":"WACHE","bind_dn":"reader","password_env":"MONITOR_TEST_PASSWORD"}},
	{"name":"ldap","hosts":["linux"],"services":["ssh"],"ldap":{"url":"ldaps://directory.example","base_dn":"ou=users,dc=example","bind_dn":"reader","password_env":"MONITOR_TEST_PASSWORD","status_attribute":"accountState","active_value":"on","disabled_value":"off"}}`)
	var accounts []account
	add := func(a account) error { accounts = append(accounts, a); return nil }
	n := 0
	err := d.sources[0].search(func(q *ldap.SearchRequest) (*ldap.SearchResult, error) {
		n++
		if q.BaseDN != "ou=users,dc=example" || !slices.Equal(q.Attributes, []string{"sAMAccountName", "userAccountControl", "objectGUID"}) || q.DerefAliases != ldap.NeverDerefAliases {
			t.Error("bad AD scope")
		}
		page := ldap.NewControlPaging(0)
		user, flags := "Anna", "514"
		if n == 1 {
			page.SetCookie([]byte("next"))
		} else {
			if string(q.Controls[0].(*ldap.ControlPaging).Cookie) != "next" {
				t.Error("missing paging cookie")
			}
			user, flags = "Bea", "512"
		}
		entry := ldap.NewEntry("uid=test", map[string][]string{"samaccountname": {user}, "userAccountControl": {flags}, "objectGUID": {"0123456789abcdef"}})
		return &ldap.SearchResult{Entries: []*ldap.Entry{entry}, Controls: []ldap.Control{page}}, nil
	}, add)
	if err != nil || n != 2 || len(accounts) != 2 || accounts[0].User != `WACHE\Anna` || accounts[0].Status != "disabled" || accounts[0].Principal == "" || accounts[1].Status != "active" {
		t.Fatalf("AD: %v %#v", err, accounts)
	}
	query := func(state string) error {
		return d.sources[1].search(func(q *ldap.SearchRequest) (*ldap.SearchResult, error) {
			if q.Filter != "(objectClass=posixAccount)" || !slices.Equal(q.Attributes, []string{"uid", "accountState", "entryUUID"}) {
				t.Error("bad LDAP attributes")
			}
			entry := ldap.NewEntry("uid=test", map[string][]string{"uid": {"Case"}, "accountState": {state}})
			return &ldap.SearchResult{Entries: []*ldap.Entry{entry}}, nil
		}, add)
	}
	if query("off") != nil || query("?") == nil || accounts[2] != (account{User: "Case", Status: "disabled"}) {
		t.Errorf("LDAP: %#v", accounts)
	}
}

func TestAmbiguousIdentityIsUnknown(t *testing.T) {
	dir := t.TempDir()
	d, _ := openForTest(t, dir, `
	{"name":"first","hosts":["host"],"services":["ssh"],"snapshot":"first.json"},
	{"name":"second","hosts":["host"],"services":["ssh"],"snapshot":"second.json"}`)
	for i, status := range []string{"active", "disabled"} {
		s := d.sources[i]
		write(t, dir, s.Name+".json", fmt.Sprintf(`{"generated_at":%q,"accounts":[{"user":"u","status":%q,"principal":%q}]}`, time.Now().UTC().Format(time.RFC3339), status, s.Name))
		s.refresh(t.Context(), d.log)
	}
	check(t, d, "host", "ssh", "", "u", "", "")
}
