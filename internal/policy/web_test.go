// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package policy

import (
	"strings"
	"testing"
	"time"

	"feuerwache.local/monitor/internal/event"
)

func TestWebOnlyAcceptsNormalizedObservations(t *testing.T) {
	hosts, err := Read(strings.NewReader(`{"hosts":[{"name":"edge","platform":"linux","collectors":["nginx","apache","native"],"allow":[]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	h := hosts["edge"]
	base := event.Record{Service: "nginx", ID: "batch", Time: time.Now(), Scope: "portal_2", Action: "web_denied", IP: "192.0.2.9", Count: 1}
	if result, err := h.Evaluate(base); err != nil || result != WebObservation || result.IsIncident() ||
		h.Accepts("apache", base) || h.Accepts("json", base) || h.Accepts("native", base) {
		t.Fatal("web source mix-up or implicit grant decision")
	}
	for i, change := range []func(*event.Record){
		func(e *event.Record) { e.Action = "web_unavailable" },
		func(e *event.Record) { e.Action = "web_request" },
		func(e *event.Record) { e.Action = "web_server_error" },
		func(e *event.Record) { e.Action = "login" },
		func(e *event.Record) { e.IP = "" },
		func(e *event.Record) { e.IP = "fe80::1%wlan" },
		func(e *event.Record) { e.Count = 2049 },
		func(e *event.Record) { e.Count = 0 },
		func(e *event.Record) { e.Scope = "/user?token=value" },
		func(e *event.Record) { e.Scope = "example.invalid" },
		func(e *event.Record) { e.User = "name" },
		func(e *event.Record) { e.Success = true },
		func(e *event.Record) { e.Observed = true },
		func(e *event.Record) { e.ClientID = "web" },
		func(e *event.Record) { e.Device = "browser" },
		func(e *event.Record) { e.Session = "metadata" },
		func(e *event.Record) { e.Service, e.Action, e.Scope = "ssh", "login", "" },
	} {
		e := base
		change(&e)
		if _, err := h.Evaluate(e); err == nil {
			t.Fatalf("allowed unexpected field %d", i)
		}
	}
	for _, cfg := range []string{
		`"collectors":["json"],"applications":["nginx"],"allow":[]`,
		`"collectors":["apache"],"allow":[{"service":"apache","user":"visitor","action":"web_denied"}]`,
		`"collectors":["nginx"],"detection":"adaptive","identities":[{"service":"nginx","user":"visitor","principal":"person"}]`,
	} {
		if _, err := Read(strings.NewReader(`{"hosts":[{"name":"edge","platform":"windows",` + cfg + `}]}`)); err == nil {
			t.Fatal("allowed unintended visitor identification or source collision")
		}
	}
}
