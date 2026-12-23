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

const fireplanOK = `{"status":"ok","data":[
	{"monitorId":1,"name":"fireplan.api","statusClass":"success","lastDowntime":"yesterday"},
	{"monitorId":2,"name":"fireplan Storage","statusClass":"success"}],
	"statistics":{"counts":{"total":2,"up":2,"down":0,"paused":0}}}`

func TestFireplan(t *testing.T) {
	one := strings.NewReplacer(`"up":2`, `"up":1`, `"down":0`, `"down":1`).Replace(strings.Replace(fireplanOK, "success", "danger", 1))
	both := strings.NewReplacer("success", "danger", `"up":1`, `"up":0`, `"down":1`, `"down":2`).Replace(one)
	for _, tc := range []struct {
		body, status string
		affected     []string
	}{
		{fireplanOK, "operational", nil},
		{one, "degraded", []string{"fireplan.api"}},
		{both, "outage", []string{"fireplan.api", "fireplan Storage"}},
		{strings.Replace(one, ".api", ".<img>", 1), "degraded", nil},
	} {
		got, err := fireplanReport([]byte(tc.body))
		if err != nil || got.status != tc.status || !slices.Equal(got.affected, tc.affected) {
			t.Errorf("%s: %+v %v", tc.status, got, err)
		}
	}
	for _, data := range []string{
		`{}`,
		strings.Replace(one, "danger", "success", 1),
		strings.Replace(one, "danger", "warning", 1),
		strings.Replace(one, `"down":1`, `"down":0,"down":1`, 1),
		strings.Replace(one, `"paused":0`, `"paused":null`, 1),
		strings.Replace(one, `"monitorId":2`, `"monitorId":1`, 1),
		strings.Replace(one, `"total":2`, `"total":3`, 1),
		strings.ReplaceAll(one, "fireplan", "other"),
		strings.Replace(one, "ok", "error", 1),
		strings.NewReplacer("danger", "black", `"paused":0`, `"paused":1`, `"down":1`, `"down":0`).Replace(one),
	} {
		if got, err := fireplanReport([]byte(data)); err != errFeed || got.status != "" {
			t.Errorf("accepted inconclusive fireplan result %+v", got)
		}
	}
}

const alarmPunktPage = `{"config":{"slug":"alarmpunkt"},"publicGroupList":[{"monitorList":[
	{"id":11,"name":"Portal"},{"id":12,"name":"Push-Relay"}]}],"maintenanceList":[]}`

func beatsFor(at time.Time, a, b int) string {
	stamp := at.UTC().Format("2006-01-02 15:04:05.000")
	return fmt.Sprintf(`{"heartbeatList":{"11":[{"status":0,"msg":"Historical failure"},{"status":%d,"time":%q}],"12":[{"status":%d,"time":%q}]}}`, a, stamp, b, stamp)
}

func TestAlarmPunkt(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 30, 0, 0, time.UTC)
	for _, tc := range []struct {
		a, b     int
		want     string
		affected []string
	}{
		{1, 1, "operational", nil},
		{1, 0, "degraded", []string{"Push-Relay"}},
		{0, 0, "outage", []string{"Portal", "Push-Relay"}},
		{3, 0, "maintenance", []string{"Portal", "Push-Relay"}},
	} {
		got, err := alarmPunktReport([]byte(alarmPunktPage), []byte(beatsFor(now, tc.a, tc.b)), now)
		if err != nil || got.status != tc.want || !slices.Equal(got.affected, tc.affected) {
			t.Errorf("%s: %+v %v", tc.want, got, err)
		}
	}
	active := strings.Replace(alarmPunktPage, `"maintenanceList":[]`, `"maintenanceList":[{"title":"Test"}]`, 1)
	if got, err := alarmPunktReport([]byte(active), []byte(beatsFor(now, 0, 0)), now); err != nil || got.status != "maintenance" {
		t.Fatalf("active maintenance %+v %v", got, err)
	}
	down := beatsFor(now, 0, 0)
	for _, tc := range [][2]string{
		{strings.Replace(alarmPunktPage, "alarmpunkt", "other", 1), down},
		{strings.Replace(alarmPunktPage, `"id":11`, `"id":12`, 1), down},
		{alarmPunktPage, beatsFor(now, 2, 0)},
		{alarmPunktPage, beatsFor(now, 1, 4)},
		{alarmPunktPage, beatsFor(now.Add(-interval), 0, 0)},
		{alarmPunktPage, beatsFor(now.Add(2*time.Minute), 0, 0)},
		{alarmPunktPage, strings.Replace(down, `"12":[`, `"12":[],"13":[`, 1)},
		{alarmPunktPage, strings.Replace(down, `"12":[`, `"13":[`, 1)},
		{alarmPunktPage, strings.Replace(down, `"12":[`, `"12":[],"12":[`, 1)},
		{alarmPunktPage, strings.ReplaceAll(down, `"status":0`, `"status":null`)},
		{alarmPunktPage, strings.ReplaceAll(down, `"status":0`, `"status":1,"STATUS":0`)},
		{alarmPunktPage, strings.ReplaceAll(down, `"time"`, `"invalid"`)},
	} {
		if got, err := alarmPunktReport([]byte(tc[0]), []byte(tc[1]), now); err != errFeed || got.status != "" {
			t.Errorf("accepted inconclusive AlarmPunkt result: %+v", got)
		}
	}
}

func TestCachedOrInvalidMeasurements(t *testing.T) {
	for name, values := range map[string][]string{
		"Age":  {"300", "1200", "-1", "unknown"},
		"Date": {time.Now().UTC().Add(-interval).Format(http.TimeFormat), time.Now().UTC().Add(2 * time.Minute).Format(http.TimeFormat), "bad date"},
	} {
		for _, value := range values {
			c := newClient()
			c.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
				resp := response("application/json", `{"page":{"url":"https://ise-online.statuspage.io"},"status":{"indicator":"major"}}`)
				resp.Header.Set(name, value)
				return resp, nil
			})
			if got, err := fetch(t.Context(), c, catalog[0]); err != errFeed || got.status != "" {
				t.Errorf("accepted %s %s: %+v", name, value, got)
			}
		}
	}
}
