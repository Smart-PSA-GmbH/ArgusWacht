// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package provider

import (
	"fmt"
	"slices"
	"testing"
	"testing/synctest"
	"time"
)

func TestConvoyPlanAggregate(t *testing.T) {
	at := time.Now().In(time.FixedZone("CET", 3600)).Format(time.RFC3339Nano)
	for _, tc := range []struct {
		overall  string
		status   string
		affected []string
	}{
		{"operational", "operational", nil},
		{"degraded", "degraded", []string{"Verkehr & Sperrungen", "Live-Tracking"}},
		{"down", "outage", []string{"Verkehr & Sperrungen", "Live-Tracking"}},
	} {
		body := fmt.Sprintf(`{"checked_at":%q,"overall":%q,"components":[
			{"name":"Verkehr & Sperrungen","state":"degraded","reason":"Ignore this text"},
			{"name":"Live-Tracking","state":"down","reason":null},
			{"name":"Live-Tracking","state":"down"},
			{"name":"<b>Portal</b>","state":"down"},
			{"name":"Routenplanung","state":"unknown"},
			{"name":"Wetterdaten","state":"operational"}]}`, at, tc.overall)
		got, err := parseConvoyPlan([]byte(body))
		if err != nil || got.status != tc.status || !slices.Equal(got.affected, tc.affected) {
			t.Errorf("%s: %+v %v", tc.overall, got, err)
		}
	}
}

func TestConvoyPlanInconclusive(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		now := time.Now()
		at := now.Format(time.RFC3339Nano)
		for _, data := range []string{
			`{"overall":"down"}`,
			`{"overall":"down","checked_at":"bad"}`,
			fmt.Sprintf(`{"checked_at":%q}`, at),
			fmt.Sprintf(`{"checked_at":%q,"overall":"unknown","components":[{"name":"Portal","state":"down"}]}`, at),
			fmt.Sprintf(`{"checked_at":%q,"overall":"outage"}`, at),
			fmt.Sprintf(`{"checked_at":%q,"overall":"down","overall":"operational"}`, at),
			fmt.Sprintf(`{"checked_at":%q,"overall":"down","components":[{"name":"Portal","state":"operational","state":"down"}]}`, at),
			fmt.Sprintf(`{"checked_at":%q,"checked_at":%q,"overall":"operational"}`, at, at),
			fmt.Sprintf(`{"checked_at":%q,"overall":"down"}`, now.Add(time.Minute+time.Second).Format(time.RFC3339)),
			fmt.Sprintf(`{"checked_at":%q,"overall":"operational"}`, now.Add(-interval).Format(time.RFC3339)),
		} {
			if got, err := parseConvoyPlan([]byte(data)); err != errFeed || got.status != "" || len(got.affected) != 0 {
				t.Errorf("accepted inconclusive summary %s: %+v %v", data, got, err)
			}
		}
		// Even a server clock slightly ahead of ours must not let one
		// observation through for two consecutive polling cycles.
		data := []byte(fmt.Sprintf(`{"checked_at":%q,"overall":"down"}`, now.Add(15*time.Second).Format(time.RFC3339)))
		if got, err := parseConvoyPlan(data); err != nil || got.status != "outage" {
			t.Fatalf("valid aggregate without components: %+v %v", got, err)
		}
		time.Sleep(interval)
		if _, err := parseConvoyPlan(data); err != errFeed {
			t.Fatal("cached response can confirm its own incident")
		}
	})
}
