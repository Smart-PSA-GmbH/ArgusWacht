// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package behavior

import (
	"strconv"
	"testing"
	"time"

	"feuerwache.local/monitor/internal/event"
	"feuerwache.local/monitor/internal/policy"
)

func chainEvent(n int) event.Record {
	return event.Record{
		ID: strconv.Itoa(n), Time: time.Unix(1_800_000_000+int64(n), 0).UTC(),
		Service: "ssh", Action: "login", User: "ops", IP: "192.0.2.1",
	}
}

func TestCorrelatorElevationChain(t *testing.T) {
	var c Correlator
	for n := range 3 {
		e := chainEvent(n)
		for range 2 {
			if got := c.Observe("linux", "directory-ops", e, nil); got != (Signals{Failures: n}) {
				t.Fatalf("failure %d or replay: %+v", n, got)
			}
		}
	}
	login := chainEvent(3)
	login.Service, login.User, login.IP, login.Success = "rdp", `WACHE\Ops`, "::ffff:192.0.2.1", true
	if got := c.Observe("windows", "directory-ops", login, nil); got != (Signals{Failures: 3, AfterFailures: true}) {
		t.Fatalf("login: %+v", got)
	}
	role := chainEvent(4)
	role.Service, role.Action, role.Scope, role.User, role.Success = "keycloak", "role_assign", "realm", "u-13", true
	want := Signals{Failures: 3, Escalation: true}
	if got := c.Observe("sso", "directory-ops", role, nil); got != want {
		t.Fatalf("assignment: %+v", got)
	}
	c.Observe("linux", "directory-ops", chainEvent(5), nil)
	if got := c.Observe("sso", "directory-ops", role, nil); got != want {
		t.Fatalf("retry changed: %+v", got)
	}
	role.ID, role.Time = "6", chainEvent(6).Time
	if got := c.Observe("sso", "directory-ops", role, func(host, service string) bool { return service != "rdp" }); got != (Signals{Failures: 4}) {
		t.Fatalf("disabled login: %+v", got)
	}
	role.ID, role.Action, role.Service, role.Scope = "7", "create", "kubernetes", "ns/rolebindings/ops/-"
	if got := c.Observe("cluster", "directory-ops", role, nil); !got.Escalation {
		t.Fatalf("role binding: %+v", got)
	}
	role.ID, role.Success = "8", false
	if got := c.Observe("cluster", "directory-ops", role, nil); got.Escalation {
		t.Fatalf("unsuccessful assignment: %+v", got)
	}
}

func TestCorrelatorScopedIDsAndIsolation(t *testing.T) {
	var c Correlator
	e := chainEvent(0)
	c.Observe("a", "linked", e, nil)
	c.Observe("b", "linked", e, nil)
	e.Service, e.Scope = "keycloak", "r1"
	c.Observe("b", "linked", e, nil)
	e.Scope = "r2"
	c.Observe("b", "linked", e, nil)
	e = chainEvent(1)
	c.Observe("b", "linked", e, func(string, string) bool { return false })
	e.Success = true
	if got := c.Observe("a", "linked", e, func(_ string, service string) bool { return service == "ssh" }); got != (Signals{Failures: 2}) {
		t.Fatalf("disabled source included: %+v", got)
	}
	e.ID = "2"
	if got := c.Observe("a", "linked", e, nil); got != (Signals{Failures: 4, AfterFailures: true}) {
		t.Fatalf("scoped IDs: %+v", got)
	}
	if got := c.Observe("b", "other", e, nil); got != (Signals{}) {
		t.Fatalf("same IP, different identity: %+v", got)
	}
	for i, ip := range []string{"192.0.2.30", "", "0.0.0.0"} {
		e.ID, e.IP = strconv.Itoa(3+i), ip
		if got := c.Observe("b", "linked", e, nil); got != (Signals{}) {
			t.Fatalf("same identity, other IP %q: %+v", ip, got)
		}
	}
}

func TestCorrelatorEventOrder(t *testing.T) {
	var c Correlator
	for _, n := range []int{6000, 0, 2, 1, -1} {
		c.Observe("sso", "u", chainEvent(n), nil)
	}
	login := chainEvent(0)
	login.ID, login.Success = "ok", true
	if got := c.Observe("sso", "u", login, nil); got != (Signals{Failures: 2}) {
		t.Fatalf("future attempts counted: %+v", got)
	}
	role := chainEvent(3)
	role.Service, role.Action, role.Success = "keycloak", "role_assign", true
	if got := c.Observe("sso", "u", role, nil); got.Escalation {
		t.Fatalf("late failures promoted a previous success: %+v", got)
	}
	login.ID, login.Time = "new", role.Time
	c.Observe("sso", "u", login, nil)
	role.ID, role.Time = "at", chainEvent(600).Time
	if got := c.Observe("sso", "u", role, nil); got != (Signals{Failures: 3, Escalation: true}) {
		t.Fatalf("ten-minute boundary: %+v", got)
	}
	role.ID, role.Time = "past", role.Time.Add(time.Nanosecond)
	if got := c.Observe("sso", "u", role, nil); got != (Signals{Failures: 2}) {
		t.Fatalf("expired failure counted: %+v", got)
	}
}

func TestCorrelatorSecrets(t *testing.T) {
	for _, tc := range []struct {
		name, source, action, scope string
		linked, disabled, failed    bool
		want                        Signals
	}{
		{"linked", "192.0.2.1", "get", "ns/secrets/item/-", true, false, false, Signals{LateralSecrets: true}},
		{"principal only", "192.0.2.2", "list", "ns/secrets/-/-", true, false, false, Signals{LateralSecrets: true}},
		{"shared NAT", "192.0.2.1", "watch", "-/secrets/-/-", false, false, false, Signals{SharedSource: true}},
		{"same username", "192.0.2.2", "get", "ns/secrets/item/-", false, false, false, Signals{}},
		{"different resource", "192.0.2.1", "get", "secrets/pods/item/log", true, false, false, Signals{}},
		{"denied", "192.0.2.1", "get", "ns/secrets/item/-", true, false, true, Signals{}},
		{"disabled host", "192.0.2.1", "get", "ns/secrets/item/-", true, true, false, Signals{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var c Correlator
			principal := func(host string, e event.Record) string {
				if tc.linked {
					return "directory-ops"
				}
				return (policy.Host{Name: host}).Principal(e)
			}
			for n, host := range []string{"a", "a", "b"} {
				e := chainEvent(n)
				e.Success = true
				c.Observe(host, principal(host, e), e, nil)
			}
			for _, n := range []int{3, 4} {
				e := chainEvent(n)
				e.Service, e.Action, e.Scope, e.IP, e.Success = "kubernetes", tc.action, tc.scope, tc.source, !tc.failed
				enabled := func(host, service string) bool { return !tc.disabled || host != "b" }
				if got := c.Observe("cluster", principal("cluster", e), e, enabled); got != tc.want {
					t.Fatalf("secrets access %d: %+v", n, got)
				}
			}
		})
	}
}

func TestCorrelatorSkipsUnconfirmedAndAnonymous(t *testing.T) {
	var c Correlator
	for _, e := range []event.Record{
		{Service: "mqtt", Action: "publish", User: "ops", Observed: true},
		{Service: "keycloak", Action: "login"},
		{Service: "kubernetes", Action: "get", User: "system:anonymous"},
		{Service: "fail2ban", Action: "ban"},
		{Service: "ipban", Action: "unban"},
		{Service: "docker", Action: "start"},
	} {
		e.ID, e.Time = "1", chainEvent(1).Time
		c.Observe("server", "directory-ops", e, nil)
	}
	if len(c.recent) != 0 {
		t.Fatal("unconfirmed or anonymous events retained")
	}
}

func TestCorrelatorBoundAndExpiry(t *testing.T) {
	var c Correlator
	for n := range correlationLimit + 1 {
		c.Observe("server", strconv.Itoa(n), chainEvent(n), nil)
	}
	if len(c.logins) != correlationLimit || len(c.byID) != correlationLimit || len(c.recent) != correlationLimit || c.recent[0].id != "1" {
		t.Fatal("overflow did not evict oldest record from every index")
	}
	c.expire(time.Now().Add(correlationWindow + time.Second))
	if len(c.logins)+len(c.byID)+len(c.recent) != 0 {
		t.Fatal("arrival-time expiry left stale references")
	}
}
