// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package flow

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const (
	triggerBase = "https://app.groupalarm.com/api/v1/flows/trigger/web/"
	triggerID   = "abcdef01-2345-4678-90ab-0123456789ab"
)

func TestNew(t *testing.T) {
	client, err := New(triggerBase + strings.ToUpper(triggerID))
	if err != nil {
		t.Fatal(err)
	}
	transport := client.httpClient.Transport.(*http.Transport)
	if transport.Proxy != nil || !transport.DisableKeepAlives || client.httpClient.Timeout != 6*time.Second {
		t.Fatal("unexpected transport or timeout")
	}
	valid := triggerBase + triggerID
	for _, raw := range []string{valid + "?secret", valid + "?id=a%20b&key=c%23d", strings.Replace(valid, ".com/", ".com:443/", 1)} {
		if c, err := New(raw); err != nil || c.url != raw {
			t.Error("valid GroupAlarm URL rejected or altered")
		}
	}
	for _, invalid := range []string{
		"", triggerBase, triggerBase + "invalid", valid[:len(valid)-1],
		strings.Replace(valid, "https:", "http:", 1),
		strings.Replace(valid, "app.", "user:secret@app.", 1),
		strings.Replace(valid, ".com/", ".com.example.org/", 1),
		strings.Replace(valid, ".com/", ".com@localhost/", 1),
		strings.Replace(valid, ".com/", ".com:8080/", 1),
		strings.Replace(valid, ".com/", ".com:/", 1),
		strings.Replace(valid, "/api/", "/%61pi/", 1),
		strings.Replace(valid, "/api/", "/other/../api/", 1),
		valid + "/", valid + "?secret=%xy", valid + "?", valid + "#secret", valid + "\n",
	} {
		c, err := New(invalid)
		if c != nil || err == nil {
			t.Errorf("accepted invalid URL %q", invalid)
		} else if strings.Contains(err.Error(), triggerID) || strings.Contains(err.Error(), "secret") {
			t.Error("validation error contains a secret")
		}
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestSend(t *testing.T) {
	alert := Alert{
		IncidentID: "IT-123", Timestamp: "2026-12-22T07:00:00Z", Host: "server-01",
		Platform: "linux", Service: "ssh", Action: "login", Reason: "source_denied", Message: "Bitte prüfen. \"IT\"",
		BeaconMAC: "secret", GatewayMAC: "secret", Longitude: "secret", Latitude: "secret", UserID: "secret",
	}.Button()
	want := map[string]string{
		"incident_id": alert.IncidentID, "timestamp": alert.Timestamp, "host": alert.Host,
		"platform": alert.Platform, "service": alert.Service, "action": "login", "reason": alert.Reason, "message": alert.Message,
		"type": "IT-Sicherheitsalarm", "deviceName": "server-01", "devicename": "server-01",
		"serial": "IT-123", "userid": alert.Message, "beacon_mac": "", "gateway_mac": "", "long": "", "lat": "",
	}
	target := strings.Replace(triggerBase, ".com/", ".com:443/", 1) + triggerID + "?auth=secret%2Btest"
	for _, status := range []int{200, 202, 204, 299, 302, 307, 400, 429, 503, 0} {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			client, err := New(target)
			if err != nil {
				t.Fatal(err)
			}
			calls := 0
			client.httpClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
				calls++
				if calls > 1 {
					t.Fatal("request was retried or redirected")
				}
				defer r.Body.Close()
				if r.Method != http.MethodPost || r.URL.String() != target || r.Header.Get("Content-Type") != "application/json" || r.Header.Get("Accept") != "application/json" {
					t.Fatal("incorrect request method, URL, or content type")
				}
				var got map[string]string
				if err := json.NewDecoder(r.Body).Decode(&got); err != nil || !reflect.DeepEqual(got, want) {
					t.Fatal("unexpected alert JSON")
				}
				if status == 0 {
					return nil, errors.New("secret transport error")
				}
				return &http.Response{
					StatusCode: status,
					Status:     strconv.Itoa(status) + " secret",
					Header:     http.Header{"Location": {"https://example.org/secret"}},
					Body:       io.NopCloser(strings.NewReader("secret response")),
				}, nil
			})
			err = client.Send(context.Background(), alert)
			if calls != 1 {
				t.Fatalf("got %d requests", calls)
			}
			if status >= 200 && status < 300 {
				if err != nil {
					t.Error(err)
				}
				return
			}
			if err == nil || strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), triggerID) {
				t.Fatal("missing or unsanitized error")
			}
			if status != 0 && !strings.Contains(err.Error(), strconv.Itoa(status)) {
				t.Error("missing HTTP status")
			}
		})
	}
}

func TestRelay(t *testing.T) {
	var calls atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) != 1 || r.Method != "POST" || r.RequestURI != "/path?key=secret" {
			t.Error("unexpected request to relay")
		}
		w.WriteHeader(http.StatusAccepted)
	}))
	defer s.Close()
	for _, invalid := range []string{"", s.URL + "/", s.URL + "/path", s.URL + "?", s.URL + "?secret", s.URL + "#fragment",
		"http://name:password@relay", "ftp://relay", "https://relay:65536", "https://relay:0"} {
		if ValidOrigin(invalid) {
			t.Error("invalid relay origin accepted")
		}
	}
	if !ValidOrigin(s.URL) || !ValidOrigin("https://[::1]:8080") {
		t.Fatal("valid relay origin rejected")
	}
	target := s.URL + "/path?key=secret"
	if _, err := New(target); err == nil {
		t.Fatal("relay accepted without opt-in")
	}
	for _, invalid := range []string{strings.Replace(target, "http:", "https:", 1), "http://127.0.0.1:0/path",
		s.URL + "@example.org/", strings.Replace(target, "//", "//name:secret@", 1), target + "#fragment", "http://example.org/path"} {
		if _, err := NewEndpoint(invalid, s.URL); err == nil {
			t.Error("unauthorized destination accepted")
		}
	}
	if _, err := NewEndpoint(triggerBase+triggerID, s.URL); err != nil {
		t.Fatal(err)
	}
	client, err := NewEndpoint(target, s.URL)
	if err != nil || calls.Load() != 0 {
		t.Fatalf("local validation failed or contacted relay: %v", err)
	}
	if err := client.Send(context.Background(), Alert{Host: "linux"}.Button()); err != nil || calls.Load() != 1 {
		t.Fatalf("relay POST failed: %v", err)
	}
}

func TestOnlyRetryFailureToConnect(t *testing.T) {
	for _, op := range []string{"dial", "write", "read"} {
		t.Run(op, func(t *testing.T) {
			c, err := New(triggerBase + triggerID)
			if err != nil {
				t.Fatal(err)
			}
			var calls int
			c.httpClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
				defer r.Body.Close()
				calls++
				var a Alert
				if err := json.NewDecoder(r.Body).Decode(&a); err != nil || a.IncidentID != "fixed-id" {
					t.Fatal("request body missing")
				}
				if calls == 1 {
					return nil, &net.OpError{Op: op, Err: errors.New("synthetic transport failure")}
				}
				return &http.Response{StatusCode: 202, Body: http.NoBody}, nil
			})
			err = c.Send(t.Context(), Alert{IncidentID: "fixed-id"})
			if op == "dial" && (err != nil || calls != 2) || op != "dial" && (err == nil || calls != 1) {
				t.Fatalf("calls=%d err=%v", calls, err)
			}
		})
	}
}
