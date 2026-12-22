// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package control

import (
	"path/filepath"
	"slices"
	"testing"
	"time"

	"feuerwache.local/monitor/internal/event"
	"feuerwache.local/monitor/internal/policy"
)

func TestConfirmedIdentityChangesPersistSeparatelyFromGrants(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	c := openServers(t, path, false)
	r := windowsCollector()
	r.Detection = "adaptive"
	r.Allow = []policy.Grant{{Service: "portal", User: "one", Action: "read", Principal: "duty"}}
	r.Identities = []policy.Identity{{Service: "portal", User: "one", Principal: "duty"}, {Service: "rdp", User: `WACHE\user`, Principal: "duty"}}
	configure(t, c, "create", r, nil)
	original, _ := c.Host(r.Name)
	c = openServers(t, path, false)
	view := serverView(t, c, r.Name)
	if !slices.Equal(view.Identities, r.Identities) || len(view.Allow) != 1 {
		t.Fatal("lost configuration after restart")
	}
	r.Identities = slices.Clone(view.Identities)
	r.Identities[0].Principal = "conflict"
	rejectChange(t, c, "update", r, nil)
	r.Identities = r.Identities[1:]
	r.Identities[0].Principal = "updated"
	configure(t, c, "update", r, nil)
	c = openServers(t, path, false)
	h, _ := c.Host(r.Name)
	if h.Instance != original.Instance || len(h.Identities) != 1 || h.Principal(event.Record{User: `wache\USER`, Service: "rdp"}) != "updated" {
		t.Fatal("mapping edit lost or unrelated target identity changed")
	}
	action := event.Record{ID: "e1", Time: time.Unix(1, 0), User: "one", Service: "portal", Action: "export", Success: true}
	if h.Principal(action) != "duty" {
		t.Fatal("existing grant no longer links this user")
	}
	if result, err := h.Evaluate(action); err != nil || result != policy.ActionDenied {
		t.Fatal("grant broadened", result, err)
	}
	action.Action = "read"
	if result, err := h.Evaluate(action); err != nil || result != policy.Allowed {
		t.Fatal("existing grant lost", result, err)
	}
}
