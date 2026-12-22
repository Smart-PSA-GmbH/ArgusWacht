// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package policy

import (
	"strings"
	"testing"
	"time"

	"feuerwache.local/monitor/internal/event"
)

const config = `{"hosts":[
    {"name":"lin","platform":"linux","allow":[
        {"service":"ssh","user":"backup","sources":["192.0.2.0/24"]},
        {"service":"ssh","user":"backup","sources":["2001:db8::/32","198.51.100.10/32"]}]},
    {"name":"win","platform":"windows","allow":[
        {"service":"rdp","user":"WEHR\\Admin","sources":["192.0.2.0/24"]},
        {"service":"network","user":"WEHR\\Admin","sources":["198.51.100.0/24"]},
        {"service":"interactive","user":"WEHR\\Dienst"}]},
    {"name":"closed","platform":"linux","allow":[]}
]}`

func TestEvaluate(t *testing.T) {
	hosts, err := Read(strings.NewReader(config))
	if err != nil {
		t.Fatal(err)
	}
	const admin = `WEHR\Admin`
	for _, tc := range []struct {
		host, service, user, ip string
		success                 bool
		want                    Result
	}{
		{"lin", "ssh", "backup", "192.0.2.5", true, Allowed},
		{"lin", "ssh", "backup", "::ffff:198.51.100.10", true, Allowed},
		{"lin", "ssh", "backup", "2001:db8:1::1", true, Allowed},
		{"lin", "ssh", "backup", "198.51.100.11", true, OutsideNetwork},
		{"lin", "ssh", "Backup", "192.0.2.5", true, UnknownAccount},
		{"lin", "ssh", "root", "192.0.2.5", false, Failed},
		{"lin", "ssh", "backup", "", true, MissingIP},
		{"closed", "ssh", "backup", "192.0.2.5", true, UnknownAccount},
		{"win", "rdp", `wehr\ADMIN`, "192.0.2.1", true, Allowed},
		{"win", "rdp", `LOCAL\Admin`, "192.0.2.1", true, UnknownAccount},
		{"win", "rdp", "Admin", "192.0.2.1", true, UnknownAccount},
		{"win", "rdp", admin, "198.51.100.8", true, OutsideNetwork},
		{"win", "network", admin, "198.51.100.8", true, Allowed},
		{"win", "network", admin, "::", true, MissingIP},
		{"win", "rdp", admin, "", true, MissingIP},
		{"win", "interactive", admin, "", true, ServiceDenied},
		{"win", "interactive", `WEHR\Dienst`, "", true, Allowed},
		{"win", "interactive", "", "", true, MissingAccount},
		{"win", "network", "", "", false, Failed},
		{"win", "ssh", admin, "192.0.2.1", true, ""},
		{"lin", "rdp", admin, "192.0.2.1", true, ""},
		{"lin", "ssh", "bad\nname", "192.0.2.1", true, ""},
		{"lin", "ssh", "backup", "fe80::1%eth0", true, ""},
		{"lin", "ssh", "backup", "invalid", true, ""},
	} {
		login := event.Record{ID: "test-1", Time: time.Unix(1, 0), Service: tc.service, User: tc.user, IP: tc.ip, Success: tc.success}
		got, err := hosts[tc.host].Evaluate(login)
		if got != tc.want || (err != nil) != (tc.want == "") {
			t.Errorf("%+v got %q, err %v", tc, got, err)
		} else if err == nil && (got.IsIncident() != (tc.success && tc.want != Allowed) || got.Text() == "") {
			t.Errorf("wrong incident classification for %+v", tc)
		}
	}
}

func TestReadRejectsInvalidConfiguration(t *testing.T) {
	for _, tc := range []struct{ from, to string }{
		{config, `{"hosts":[]}`},
		{config, config + " {}"},
		{`"lin"`, `"win"`},
		{`"lin"`, `"bad name"`},
		{`"linux"`, `"other"`},
		{`"allow":[]`, `"allow":null`},
		{`"allow":[]`, `"allow":[],"allow":[]`},
		{`"allow":[]`, `"allow":[],"Allow":[]`},
		{`"allow":[]`, `"allow":[],"typo":1`},
		{`"ssh"`, `"rdp"`},
		{`"network"`, `"ssh"`},
		{`"backup"`, `"  "`},
		{`"backup"`, `"bad\nname"`},
		{`["192.0.2.0/24"]`, "[]"},
		{`"interactive"`, `"rdp"`},
		{`"rdp"`, `"interactive"`},
		{"192.0.2.0/24", "192.0.2.1/24"},
		{"192.0.2.0/24", "::ffff:192.0.2.0/120"},
		{"192.0.2.0/24", "192.0.2.0/33"},
	} {
		input := strings.Replace(config, tc.from, tc.to, 1)
		if _, err := Read(strings.NewReader(input)); err == nil {
			t.Errorf("accepted replacement %q with %q", tc.from, tc.to)
		}
	}
}

func TestInvalidEvent(t *testing.T) {
	for _, tc := range []struct {
		platform, id string
		at           time.Time
	}{
		{"linux", "bad/id", time.Unix(1, 0)},
		{"linux", "test", time.Time{}},
		{"unknown", "test", time.Unix(1, 0)},
	} {
		_, err := (Host{Platform: tc.platform}).Evaluate(event.Record{ID: tc.id, Time: tc.at, Service: "ssh"})
		if err == nil {
			t.Errorf("accepted %+v", tc)
		}
	}
}
