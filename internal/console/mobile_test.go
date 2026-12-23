// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package console

import (
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"

	"feuerwache.local/monitor/internal/control"
	"feuerwache.local/monitor/internal/lanalarm"
)

func TestMobileSetupRequiresLocalAdministration(t *testing.T) {
	log := slog.New(slog.DiscardHandler)
	hub, err := lanalarm.OpenBridge(t.TempDir(), log, "192.168.10.17")
	if err != nil {
		t.Fatal(err)
	}
	defer hub.Close()
	for _, tc := range []struct {
		auth, header, otherOrigin, demo bool
		method, body                    string
		want                            int
	}{
		{false, true, false, false, "GET", "", 401},
		{true, false, false, false, "GET", "", 403},
		{true, true, true, false, "GET", "", 403},
		{true, true, false, true, "GET", "", 404},
		{true, true, false, false, "GET", "", 200},
		{true, true, false, false, "POST", `{"revision":7,"operation":"disable"}`, 409},
		{true, true, false, false, "POST", `{"revision":1,"operation":"enable","address":"0.0.0.0"}`, 422},
		{true, true, false, false, "POST", `{"revision":1,"operation":"pair","name":"wrong","token":"unexpected"}`, 400},
		{true, true, true, false, "POST", `{"revision":1,"operation":"pair","name":"lab"}`, 403},
		{true, true, false, false, "DELETE", "", 405},
	} {
		cfg, err := control.Open("", nil, "", tc.demo)
		if err != nil {
			t.Fatal(err)
		}
		h := HandlerWithLearning(nil, cfg, new(Logs), "", adminPassword, log, Learning{Mobile: hub}, "")
		r := httptest.NewRequest(tc.method, "http://localhost/api/mobile", strings.NewReader(tc.body))
		r.Header.Set("Content-Type", "application/json")
		if tc.auth {
			r.SetBasicAuth("admin", adminPassword)
		}
		if tc.header {
			r.Header.Set("X-Monitor", "1")
		}
		if tc.otherOrigin {
			r.Header.Set("Origin", "https://other.invalid")
		}
		w := request(h, r)
		if w.Code != tc.want || w.Header().Get("Cache-Control") != "no-store" || strings.Contains(w.Body.String(), "192.168.10.17") != (tc.want == 200) {
			t.Fatalf("got %d for %+v", w.Code, tc)
		}
	}
}
