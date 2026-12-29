// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package provider

import (
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func response(contentType, body string) *http.Response {
	return &http.Response{
		StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {contentType}},
		Body: io.NopCloser(strings.NewReader(body)), ContentLength: -1,
	}
}

func TestCatalog(t *testing.T) {
	expected := map[string]string{
		"ise":                       "https://ise-online.statuspage.io/api/v2/summary.json",
		"groupalarm":                "https://status.groupalarm.com/api/v2/summary.json",
		"divera":                    "https://api.instatus.com/status/divera247-status.de/v3/summary.json",
		"alamos":                    "https://alamos.betteruptime.com/index.json",
		"feuersoftware":             "https://status.feuersoftware.com/index.json",
		"feuersoftware-leitstellen": "https://leitstellen-status.feuersoftware.com/index.json",
		"fireplan":                  "https://status.fireplan.de/api/getMonitorList/pL9jLszJxK",
		"alarmpunkt":                "https://status.alarmpunkt.de/api/status-page/alarmpunkt",
		"collact":                   "https://api.instatus.com/status/status.collact.ch/v3/summary.json",
		"convoyplan":                "https://web.convoyplan.de/api/status/public",
		"floriax":                   "https://status.floriax.de/api/summary",
	}
	client := newClient()
	if client.Timeout != 10*time.Second {
		t.Fatal(client.Timeout)
	}
	for _, src := range catalog {
		client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if r.URL.String() != expected[src.id] || r.Method != "GET" || r.Body != nil || len(r.Header) != 1 || r.Header.Get("Accept") != "application/json" {
				t.Fatalf("unexpected request: %v", r)
			}
			delete(expected, src.id)
			switch src.path {
			case floriaXFeed:
				return response("application/json", floriaXSummary(time.Now(), "operational", "unreported")), nil
			case instatus:
				return response("application/json", fmt.Sprintf(`{"page":{"url":%q,"status":"UP"}}`, src.base)), nil
			case fireplanFeed:
				return response("application/json", fireplanOK), nil
			case alarmPunktFeed:
				if r.URL.Path == alarmPunktFeed {
					expected[src.id] = "https://status.alarmpunkt.de/api/status-page/heartbeat/alarmpunkt"
					return response("application/json", alarmPunktPage), nil
				}
				return response("application/json", beatsFor(time.Now(), 1, 1)), nil
			case convoyPlan:
				return response("application/json", fmt.Sprintf(`{"checked_at":%q,"overall":"operational","components":[{"name":"Portal","state":"operational"}]}`, time.Now().UTC().Format(time.RFC3339Nano))), nil
			case betterStack:
				domain := fmt.Sprintf("%q", r.Host)
				if src.id == "alamos" {
					domain = "null"
				}
				return response("text/html; charset=utf-8", fmt.Sprintf(`{"data":{"type":"status_page","attributes":{"subdomain":"alamos","custom_domain":%s,"aggregate_state":"operational"}}}`, domain)), nil
			default:
				return response("application/json; charset=utf-8", fmt.Sprintf(`{"page":{"url":"%s/"},"status":{"indicator":"none"}}`, src.base)), nil
			}
		})
		if result, err := fetch(t.Context(), client, src); err != nil || result.status != "operational" {
			t.Fatalf("%s: %+v %v", src.id, result, err)
		}
	}
	if len(expected) != 0 {
		t.Fatalf("missing providers: %v", expected)
	}
	if _, err := fetch(t.Context(), client, source{base: "https://example.org", path: statuspage}); err != errFeed {
		t.Fatal("allowed external source")
	}
}

func TestPublicOnly(t *testing.T) {
	pub := netip.MustParseAddr("1.1.1.1")
	if publicOnly(nil) || !publicOnly([]netip.Addr{pub, netip.MustParseAddr("2606:4700:4700::1111")}) {
		t.Fatal("public address validation")
	}
	for _, bad := range []string{"127.0.0.1", "::1", "10.0.0.1", "fd00::1", "::ffff:192.168.10.1", "169.254.169.254", "fe80::100", "100.64.0.1", "2001:db8::1"} {
		if publicOnly([]netip.Addr{pub, netip.MustParseAddr(bad)}) {
			t.Errorf("allowed mixed address set containing %s", bad)
		}
	}
	for _, addr := range []string{"example.org:443", "127.0.0.1:443", "status.groupalarm.com:8443", "status.groupalarm.com"} {
		if _, err := dialPublic(t.Context(), "tcp", addr); err != errFeed {
			t.Errorf("accepted %s", addr)
		}
	}
}

func TestInstatusV3(t *testing.T) {
	const components = `{"components":[
		{"name":"Group","isParent":true,"status":"MAJOROUTAGE","children":[
			{"name":"Routing","status":"PARTIALOUTAGE","description":"Ignore this"},
			{"name":"Routing","status":"MAJOROUTAGE"},
			{"name":"Web","status":"OPERATIONAL"},
			{"name":"<b>App</b>","status":"MAJOROUTAGE"},
			{"name":"WDX3","status":"DEGRADEDPERFORMANCE"}]},
		{"name":"SMS","status":"MAJOROUTAGE"},
		{"name":"Cloud","status":"UNDERMAINTENANCE"}]}`
	for _, src := range catalog {
		if src.path != instatus {
			continue
		}
		for _, tc := range []struct {
			status, want string
			names        []string
		}{
			{"HASISSUES", "degraded", []string{"Routing", "WDX3", "SMS"}},
			{"UNDERMAINTENANCE", "maintenance", []string{"Cloud"}},
		} {
			client := newClient()
			calls := 0
			client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
				calls++
				base := "https://api.instatus.com/status/" + strings.TrimPrefix(src.base, "https://") + "/v3/"
				if calls == 1 && r.URL.String() == base+"summary.json" {
					return response("application/json", fmt.Sprintf(`{"page":{"url":%q,"status":%q}}`, src.base, tc.status)), nil
				}
				if calls == 2 && r.URL.String() == base+"components.json" {
					return response("application/json", components), nil
				}
				t.Fatalf("unexpected URL %s", r.URL)
				return nil, errFeed
			})
			got, err := fetch(t.Context(), client, src)
			if err != nil || calls != 2 || got.status != tc.want || !slices.Equal(got.affected, tc.names) {
				t.Errorf("%s %s: %+v %v", src.id, tc.status, got, err)
			}
		}
	}
}

func TestInstatusV3Validation(t *testing.T) {
	src := catalog[2]
	const summary = `{"page":{"url":"https://divera247-status.de","status":"HASISSUES"}}`
	for _, tc := range []struct {
		body  string
		stale bool
	}{
		{strings.Replace(summary, "divera247-status.de", "status.collact.ch", 1), false},
		{strings.Replace(summary, "HASISSUES", "DOWN", 1), false},
		{summary, true},
	} {
		client := newClient()
		calls := 0
		client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
			calls++
			res := response("application/json", tc.body)
			if tc.stale {
				res.Header.Set("Age", "1309")
			}
			return res, nil
		})
		if _, err := fetch(t.Context(), client, src); err != errFeed || calls != 1 {
			t.Errorf("inconclusive summary triggered retry or detail request: %d calls, %v", calls, err)
		}
		if _, err := readFeed(t.Context(), client, src, "/summary.json"); err != errFeed || calls != 1 {
			t.Fatal("allowed legacy URL")
		}
	}
	for _, fail := range []string{"network", "stale", "malformed", "unknown"} {
		client := newClient()
		calls := 0
		client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
			calls++
			if calls == 1 {
				return response("application/json", summary), nil
			}
			switch fail {
			case "network":
				return nil, errFeed
			case "stale":
				res := response("application/json", `{"components":[{"name":"App","status":"MAJOROUTAGE"}]}`)
				res.Header.Set("Date", time.Now().Add(-interval).UTC().Format(http.TimeFormat))
				return res, nil
			case "malformed":
				return response("application/json", `{"components":[{"name":"App","status":"OPERATIONAL","status":"MAJOROUTAGE"}]}`), nil
			default:
				return response("application/json", `{"components":[{"name":"App","status":"OTHER"}]}`), nil
			}
		})
		if got, err := fetch(t.Context(), client, src); err != nil || calls != 2 || got.status != "degraded" || len(got.affected) != 0 {
			t.Errorf("%s detail changed primary status: %+v %v", fail, got, err)
		}
	}
}

func TestRejectUnexpectedResponses(t *testing.T) {
	valid := `{"page":{"url":"https://ise-online.statuspage.io"},"status":{"indicator":"major"}}`
	for _, tc := range []struct {
		code       int
		kind, body string
	}{
		{302, "application/json", valid},
		{503, "application/json", valid},
		{200, "text/html", valid},
		{200, "application/json", valid + strings.Repeat(" ", maxBody)},
		{200, "application/json", valid + "{}"},
		{200, "application/json", strings.Replace(valid, "major", "unrecognized", 1)},
		{200, "application/json", strings.Replace(valid, "ise-online.statuspage.io", "example.org", 1)},
		{200, "application/json", strings.Replace(valid, `"major"`, `"major","indicator":"none"`, 1)},
		{200, "application/json", strings.Replace(valid, `"major"`, `"major","description":"`+"\xff"+`"`, 1)},
	} {
		c := newClient()
		calls := 0
		c.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
			calls++
			resp := response(tc.kind, tc.body)
			resp.StatusCode = tc.code
			resp.Header.Set("Location", "https://example.org/")
			return resp, nil
		})
		if _, err := fetch(t.Context(), c, catalog[0]); err != errFeed || calls != 1 {
			t.Errorf("expected generic error with no retries or redirects: %d %v", calls, err)
		}
	}
}

func TestParseStatusPages(t *testing.T) {
	for indicator, want := range map[string]string{"none": "operational", "minor": "degraded", "major": "outage", "critical": "outage", "maintenance": "maintenance"} {
		data := fmt.Sprintf(`{"page":{"url":"https://status.groupalarm.com"},"status":{"indicator":"%s"},
		"components":[{"name":"App","status":"operational"},{"name":"API","status":"partial_outage"},
		{"name":"API","status":"major_outage"},{"name":"<b>HTML</b>","status":"major_outage"},{"name":"A\nB","status":"major_outage"}]}`, indicator)
		got, err := parse(catalog[1], []byte(data))
		if err != nil || got.status != want || !slices.Equal(got.affected, []string{"API"}) {
			t.Errorf("Statuspage %s: %+v %v", indicator, got, err)
		}
	}
	for status, want := range map[string]string{"UP": "operational", "HASISSUES": "degraded", "UNDERMAINTENANCE": "maintenance", "DOWN": ""} {
		data := fmt.Sprintf(`{"page":{"url":"https://divera247-status.de","status":"%s"},"components":[{"name":"Unrelated","status":"major_outage"}]}`, status)
		got, err := parse(catalog[2], []byte(data))
		if (err != nil) != (want == "") || got.status != want || len(got.affected) != 0 {
			t.Errorf("Instatus %s: %+v %v", status, got, err)
		}
	}
	for aggregate, want := range map[string]string{"operational": "operational", "degraded": "degraded", "downtime": "outage", "maintenance": "maintenance"} {
		data := fmt.Sprintf(`{"data":{"type":"status_page","attributes":{"custom_domain":"status.feuersoftware.com","aggregate_state":"%s"}},
		"included":[{"type":"status_page_resource","attributes":{"public_name":"Backend","status":"degraded"}},
		{"type":"status_report","attributes":{"public_name":"Old incident","aggregate_state":"downtime","status":"downtime"}},
		{"type":"status_page_resource","attributes":{"public_name":"App","status":"operational","status_history":[{"status":"downtime"}]}}]}`, aggregate)
		got, err := parse(catalog[4], []byte(data))
		if err != nil || got.status != want || !slices.Equal(got.affected, []string{"Backend"}) {
			t.Errorf("Better Stack %s: %+v %v", aggregate, got, err)
		}
		if _, err := parse(catalog[5], []byte(data)); err == nil {
			t.Error("accepted a different status page from the same vendor")
		}
	}
	for _, body := range []string{"<html>login</html>", `{"data":{"type":"status_report","attributes":{"aggregate_state":"downtime","subdomain":"alamos"}}}`, `{"data":{"type":"status_page","attributes":{"aggregate_state":"incident","subdomain":"alamos"}}}`} {
		if _, err := parse(catalog[3], []byte(body)); err != errFeed {
			t.Error("accepted unexpected Better Stack response")
		}
	}
}
