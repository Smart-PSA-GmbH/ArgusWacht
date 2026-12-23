// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package console

import (
	"slices"
	"strings"
	"testing"
)

func TestRenameServerAPI(t *testing.T) {
	h, _ := dashboard(t, false, adminPassword, "")
	if w := request(h, serverPost(addCollector)); w.Code != 200 {
		t.Fatal("collector fixture")
	}
	const rename = `{"revision":2,"operation":"rename","server":{"name":"win-1"},"display_name":"Wache Süd"}`
	r := serverPost(rename)
	r.Header.Del("X-Monitor")
	if w := request(h, r); w.Code != 403 {
		t.Fatal("missing CSRF guard")
	}
	for _, tc := range []struct {
		body string
		want int
	}{
		{strings.Replace(rename, `,"display_name":"Wache Süd"`, "", 1), 400},
		{strings.Replace(rename, `"Wache Süd"`, "null", 1), 400},
		{strings.Replace(rename, `"Wache Süd"`, `"A","display_name":"B"`, 1), 400},
		{strings.Replace(rename, `"win-1"`, `"win-1","critical":false`, 1), 400},
		{strings.Replace(rename, `"win-1"`, `"win-1","password":"ignored"`, 1), 400},
		{strings.Replace(rename, `"Wache Süd"`, `"A","source":"ipban"`, 1), 400},
		{strings.Replace(rename, `"rename"`, `"remove"`, 1), 400},
		{strings.Replace(rename, "Wache Süd", "<unsafe>", 1), 422},
		{strings.Replace(rename, "win-1", "lin", 1), 422},
		{strings.Replace(rename, "Wache Süd", "LIN", 1), 422},
		{strings.Replace(rename, `"revision":2`, `"revision":1`, 1), 409},
		{rename, 200},
		{rename, 409},
	} {
		w := request(h, serverPost(tc.body))
		if w.Code != tc.want || strings.Contains(w.Body.String(), "ignored") {
			t.Errorf("%s returned %d, want %d", tc.body, w.Code, tc.want)
		}
	}
	state := readServerState(t, h)
	if state.Config.Revision != 3 || !slices.Equal(state.Config.Disabled, []string{"win-1"}) || len(state.Logs) != 2 || state.Logs[1].Host != "win-1" || state.Logs[1].Operation != "rename" {
		t.Fatal("unexpected configuration or log after rename")
	}
	found := false
	for _, v := range state.Hosts {
		if v.Name == "win-1" {
			found = v.DisplayName == "Wache Süd"
		}
	}
	if !found {
		t.Fatal("display name missing in dashboard")
	}
	reset := `{"revision":3,"operation":"rename","server":{"name":"win-1"},"display_name":""}`
	if w := request(h, serverPost(reset)); w.Code != 200 {
		t.Fatal("reset failed")
	}
	readServerState(t, h, "Wache Süd", "display_name")
}
