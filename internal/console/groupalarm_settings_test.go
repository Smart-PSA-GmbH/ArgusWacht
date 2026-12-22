// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package console

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"feuerwache.local/monitor/internal/control"
)

func groupAlarmGet() *http.Request {
	r := httptest.NewRequest(http.MethodGet, serverOrigin+"/api/groupalarm", nil)
	r.SetBasicAuth("admin", adminPassword)
	r.Header.Set("X-Monitor", "1")
	r.Header.Set("Origin", serverOrigin)
	r.Header.Set("Sec-Fetch-Site", "same-origin")
	return r
}

func postGroupAlarm(t *testing.T, h http.Handler, body string, want int) {
	t.Helper()
	r := serverPost(body)
	r.URL.Path = "/api/settings"
	w := request(h, r)
	if w.Code != want || !json.Valid(w.Body.Bytes()) || strings.Contains(w.Body.String(), "private-") {
		t.Fatalf("settings POST returned %d (want %d), invalid JSON or unredacted triggers", w.Code, want)
	}
}

func TestGroupAlarmReadGuards(t *testing.T) {
	h, _ := dashboard(t, false, adminPassword, "")
	postGroupAlarm(t, h, `{"revision":1,"endpoint":"https://app.groupalarm.com/api/v1/flows/trigger/web/abcdef01-2345-4678-90ab-0123456789ab?key=private-query"}`, 200)
	for _, tc := range []struct {
		change func(*http.Request)
		want   int
	}{
		{func(r *http.Request) { r.Header.Del("Authorization") }, 401},
		{func(r *http.Request) { r.SetBasicAuth("admin", "wrong") }, 401},
		{func(r *http.Request) { r.Header.Del("X-Monitor") }, 403},
		{func(r *http.Request) { r.Header.Add("X-Monitor", "1") }, 403},
		{func(r *http.Request) { r.Header.Set("Origin", "https://localhost:9001") }, 403},
		{func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") }, 403},
		{func(r *http.Request) { r.Method = http.MethodPost }, 405},
	} {
		r := groupAlarmGet()
		tc.change(r)
		w := request(h, r)
		if w.Code != tc.want || strings.Contains(w.Body.String(), "private-") {
			t.Errorf("protected flow settings returned %d (want %d) or exposed a trigger", w.Code, tc.want)
		}
	}
}

func TestGroupAlarmActivationAndReload(t *testing.T) {
	relay := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("configuration or activation triggered an outbound request")
	}))
	defer relay.Close()
	path := filepath.Join(t.TempDir(), "settings.json")
	open := func() (*control.Control, http.Handler) {
		t.Helper()
		cfg, err := control.Open(path, nil, relay.URL, false)
		if err != nil {
			t.Fatal(err)
		}
		var logs Logs
		return cfg, Handler(nil, cfg, &logs, "", adminPassword, slog.New(slog.NewJSONHandler(&logs, nil)))
	}
	cfg, h := open()
	check := func(revision int, alarm, messenger string, alarmOn, messengerOn bool) {
		t.Helper()
		w := request(h, groupAlarmGet())
		var fields map[string]any
		if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(w.Body.Bytes(), &fields) != nil ||
			len(fields) != 3 || fields["revision"] != float64(revision) || fields["endpoint"] != alarm || fields["messenger_endpoint"] != messenger {
			t.Fatalf("unexpected GroupAlarm settings at revision %d (status %d)", revision, w.Code)
		}
		view := readServerState(t, h, "private-").Config
		send, _ := cfg.Delivery()
		if view.Revision != revision || view.Enabled != alarmOn || view.MessengerEnabled != messengerOn ||
			(send != nil) != alarmOn || (cfg.Messenger() != nil) != messengerOn {
			t.Fatalf("incorrect channel state at revision %d", revision)
		}
	}

	alarm := relay.URL + "/private-alarm?key=private-a&mode=one"
	messenger := relay.URL + "/private-chat?key=private-b"
	both := fmt.Sprintf(`{"revision":1,"endpoint":%q,"messenger_endpoint":%q,"enabled":true,"messenger_enabled":true`, alarm, messenger)
	for _, flags := range []string{"", `,"confirm_alarm":true`, `,"confirm_messenger":true`} {
		postGroupAlarm(t, h, both+flags+"}", 422)
		check(1, "", "", false, false)
	}
	postGroupAlarm(t, h, both+`,"confirm_alarm":false,"confirm_alarm":true,"confirm_messenger":true}`, 400)
	postGroupAlarm(t, h, both+`,"confirm_alarm":true,"confirm_messenger":"true"}`, 400)
	postGroupAlarm(t, h, both+`,"confirm_alarm":true,"confirm_messenger":true}`, 200)
	check(2, alarm, messenger, true, true)
	postGroupAlarm(t, h, `{"revision":1,"endpoint":"","enabled":false}`, 409)
	check(2, alarm, messenger, true, true)
	cfg, h = open()
	check(2, alarm, messenger, true, true)
	// Loading persisted settings in an unauthenticated demo must not expose
	// the URLs that are visible to the regular administrator above.
	demo, err := control.Open(path, nil, relay.URL, true)
	if err != nil {
		t.Fatal(err)
	}
	if v := demo.FlowSettings(); v.Endpoint != "" || v.MessengerEndpoint != "" {
		t.Fatal("demo exposed persisted live triggers")
	}

	replacement := relay.URL + "/private-replacement"
	postGroupAlarm(t, h, fmt.Sprintf(`{"revision":2,"endpoint":%q}`, replacement), 200)
	check(3, replacement, messenger, false, true)
	postGroupAlarm(t, h, `{"revision":3,"enabled":true,"messenger_enabled":false}`, 200)
	check(4, replacement, messenger, true, false)
	postGroupAlarm(t, h, fmt.Sprintf(`{"revision":4,"endpoint":%q,"enabled":true,"confirm_alarm":true}`, alarm), 200)
	check(5, alarm, messenger, true, false)
	postGroupAlarm(t, h, fmt.Sprintf(`{"revision":5,"messenger_endpoint":%q,"messenger_enabled":true,"confirm_messenger":true}`, replacement), 200)
	check(6, alarm, replacement, true, true)
}

func TestDemoRejectsConfirmedGroupAlarmActivation(t *testing.T) {
	h, _ := dashboard(t, true, "", "")
	const base = "https://app.groupalarm.com/api/v1/flows/trigger/web/"
	postGroupAlarm(t, h, `{"revision":1,"endpoint":"`+base+`abcdef01-2345-4678-90ab-0123456789ab","enabled":true,"confirm_alarm":true}`, 422)
	postGroupAlarm(t, h, `{"revision":1,"messenger_endpoint":"`+base+`fedcba98-2345-4678-90ab-0123456789ab","messenger_enabled":true,"confirm_messenger":true}`, 422)
	if v := readServerState(t, h).Config; !v.Demo || v.Enabled || v.MessengerEnabled || v.Revision != 1 {
		t.Fatal("demo accepted confirmed live delivery")
	}
	const trigger = base + "abcdef01-2345-4678-90ab-0123456789ab"
	postGroupAlarm(t, h, `{"revision":1,"endpoint":"`+trigger+`"}`, 200)
	r := groupAlarmGet()
	r.Header.Del("Authorization")
	w := request(h, r)
	if w.Code != 200 || !strings.Contains(w.Body.String(), trigger) {
		t.Fatal("demo lost the trigger entered in memory")
	}
}
