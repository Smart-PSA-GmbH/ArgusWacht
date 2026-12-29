// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package provider

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

func floriaXSummary(now time.Time, overall, push string) string {
	return fmt.Sprintf(`{"generatedAt":%[1]q,"status":%[2]q,"components":[
		{"id":"web","name":"Web-App","status":"operational","automatic":true,"checkedAt":%[1]q,"measured":"operational"},
		{"id":"api","name":"FloriaX API","status":"operational","automatic":true,"checkedAt":%[1]q,"measured":"operational"},
		{"id":"mqtt","name":"MQTT-Broker","status":"operational","automatic":true,"checkedAt":%[1]q,"measured":"operational"},
		{"id":"groupalarm","name":"GroupAlarm","status":"operational","automatic":true,"checkedAt":%[1]q,"measured":"operational"},
		{"id":"alarm","name":"Alarmverarbeitung","status":"unreported","automatic":false},
		{"id":"push","name":"Push-Benachrichtigungen","status":%[3]q,"automatic":false},
		{"id":"database","name":"Datenbank","status":"unreported","automatic":false},
		{"id":"ios","name":"iOS-App","status":"unreported","automatic":false},
		{"id":"android","name":"Android-App","status":"unreported","automatic":false}
	],"incidents":[{"status":"resolved","impact":"major","title":"Do not relay this"}]}`,
		now.UTC().Format(time.RFC3339), overall, push)
}

func TestFloriaXCurrentStatus(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	for _, tc := range []struct {
		overall, push, status string
		affected              []string
	}{
		{"operational", "unreported", "operational", nil},
		{"degraded", "degraded", "degraded", []string{"Push-Benachrichtigungen"}},
		{"partial", "partial", "degraded", []string{"Push-Benachrichtigungen"}},
		{"major", "major", "outage", []string{"Push-Benachrichtigungen"}},
		{"maintenance", "maintenance", "maintenance", []string{"Push-Benachrichtigungen"}},
	} {
		got, err := floriaXReport([]byte(floriaXSummary(now, tc.overall, tc.push)), now)
		if err != nil || got.status != tc.status || !slices.Equal(got.affected, tc.affected) {
			t.Errorf("%s: %+v %v", tc.overall, got, err)
		}
	}
	automatic := strings.Replace(floriaXSummary(now, "major", "unreported"), `"status":"operational"`, `"status":"major"`, 1)
	automatic = strings.Replace(automatic, `"measured":"operational"`, `"measured":"major"`, 1)
	if got, err := floriaXReport([]byte(automatic), now); err != nil || got.status != "outage" || !slices.Equal(got.affected, []string{"Web-App"}) {
		t.Errorf("probe outage: %+v %v", got, err)
	}
}

func TestFloriaXUnconfirmed(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	ok := floriaXSummary(now, "operational", "unreported")
	for name, data := range map[string]string{
		"empty":             "{}",
		"placeholder":       `{"status":"operational"}`,
		"unknown":           floriaXSummary(now, "unknown", "unknown"),
		"missing probe":     strings.Replace(ok, `"api"`, `"other"`, 1),
		"duplicate":         strings.Replace(ok, `"push"`, `"alarm"`, 1),
		"not measured":      strings.Replace(ok, `"automatic":true`, `"automatic":false`, 1),
		"missing stamp":     strings.Replace(ok, "checkedAt", "checked", 1),
		"stale measurement": strings.Replace(ok, `"checkedAt":"`+now.Format(time.RFC3339), `"checkedAt":"`+now.Add(-3*time.Minute-time.Second).Format(time.RFC3339), 1),
		"contradiction":     floriaXSummary(now, "operational", "major"),
		"false outage":      floriaXSummary(now, "major", "unreported"),
		"unexpected":        floriaXSummary(now, "partial", "unexpected"),
		"stale":             floriaXSummary(now.Add(-interval), "major", "major"),
		"future":            floriaXSummary(now.Add(2*time.Minute), "operational", "unreported"),
		"duplicate key":     strings.Replace(ok, `"generatedAt"`, `"status":"major","generatedAt"`, 1),
	} {
		if got, err := floriaXReport([]byte(data), now); err != errFeed || got.status != "" || got.affected != nil {
			t.Errorf("accepted %s: %+v %v", name, got, err)
		}
	}
}

func TestFloriaXProvisioning(t *testing.T) {
	m := openMonitor(t, t.TempDir())
	w := m.items["floriax"]
	if w == nil || w.view.URL != "https://status.floriax.de/" || w.view.Enabled || !w.view.SupportsOutageOnly {
		t.Fatalf("unexpected initial configuration: %+v", w)
	}
	if _, err := m.Set(m.View().Revision, "floriax", true); err != nil {
		t.Fatal(err)
	}
	src := catalog[slices.IndexFunc(catalog[:], func(s source) bool { return s.id == "floriax" })]
	for _, code := range []int{404, 200} {
		m.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if r.URL.String() != "https://status.floriax.de/api/summary" {
				t.Fatal(r.URL)
			}
			resp := response("text/html", "<html>Provisioning</html>")
			if code == 404 {
				resp = response("application/json", floriaXSummary(time.Now(), "major", "major"))
			}
			resp.StatusCode = code
			return resp, nil
		})
		result, err := fetch(t.Context(), m.client, src)
		_, send := m.record(t.Context(), w, w.changed, result, err, interval)
		if err != errFeed || send || !w.view.Failed || w.view.Status != "unknown" || m.cfg.Enabled["floriax"].State != "clear" {
			t.Errorf("provisioning response %d: %+v %v", code, w.view, err)
		}
	}
}
