// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package console

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"feuerwache.local/monitor/internal/pairing"
)

const listenForClients = `{"operation":"listen","revision":2}`

func TestClientRequestGuards(t *testing.T) {
	h, hub := pairingDashboard(t)
	for _, tc := range []struct {
		body string
		want int
	}{
		{`{"operation":"listen","name":"win-1","revision":2}`, 400},
		{`{"operation":"listen","id":"stale","revision":2}`, 409},
		{`{"operation":"listen","revision":1}`, 409},
		{`{"operation":"listen","revision":2,"requests":true}`, 400},
		{`{"operation":"confirm","revision":2}`, 400},
		{`{"operation":"cancel","revision":2}`, 409},
	} {
		if w := request(h, pairingPost(tc.body)); w.Code != tc.want {
			t.Errorf("%s returned %d", tc.body, w.Code)
		}
	}
	for _, tc := range []struct {
		header string
		value  string
		want   int
	}{
		{"Authorization", "", 401},
		{"X-Monitor", "", 403},
		{"Sec-Fetch-Site", "cross-site", 403},
	} {
		r := pairingPost(listenForClients)
		r.Header.Set(tc.header, tc.value)
		if w := request(h, r); w.Code != tc.want {
			t.Error("unguarded registration window", tc.header, w.Code)
		}
	}
	for _, tc := range []struct {
		method string
		auth   bool
		origin string
		want   int
	}{
		{"GET", false, serverOrigin, 401},
		{"POST", true, serverOrigin, 405},
		{"GET", true, "https://other.example", 403},
		{"GET", true, serverOrigin, 204},
	} {
		r := httptest.NewRequest(tc.method, serverOrigin+"/api/pairing/events", nil)
		if tc.auth {
			r.SetBasicAuth("admin", adminPassword)
		}
		r.Header.Set("Origin", tc.origin)
		if w := request(h, r); w.Code != tc.want {
			t.Error("event stream", w.Code, tc.want)
		}
	}
	if hub.View() != (pairing.View{}) {
		t.Fatal("request window must default to off")
	}
}

func TestClientRequestStream(t *testing.T) {
	h, hub := pairingDashboard(t)
	if w := request(h, pairingPost(listenForClients)); w.Code != 200 {
		t.Fatal("could not listen", w.Code)
	}
	v := pairingState(t, h)
	if v == nil || !v.Requests || v.ID == "" || v.Name != "" {
		t.Fatal("wrong request state")
	}
	if w := request(h, pairingPost(openPairing)); w.Code != 409 {
		t.Fatal("allowed targeted pairing during new client request")
	}
	srv := httptest.NewServer(h)
	defer srv.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	r, err := http.NewRequestWithContext(ctx, "GET", srv.URL+"/api/pairing/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	r.SetBasicAuth("admin", adminPassword)
	r.Header.Set("Origin", srv.URL)
	r.Header.Set("Sec-Fetch-Site", "same-origin")
	resp, err := srv.Client().Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 || resp.Header.Get("Cache-Control") != "no-store" || resp.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatal("bad stream headers")
	}
	reader := bufio.NewReader(resp.Body)
	if s, err := reader.ReadString('\n'); err != nil || s != ": connected\n" {
		t.Fatal("stream did not flush", s, err)
	}
	body := fmt.Sprintf(`{"operation":"cancel","name":"","revision":2,"id":%q}`, v.ID)
	if w := request(h, pairingPost(body)); w.Code != 200 || hub.View() != (pairing.View{}) {
		t.Fatal("could not close request window")
	}
	if data, err := io.ReadAll(reader); err != nil || string(data) != "\ndata: changed\n\n" {
		t.Fatal("expected only a change signal", err)
	}
	if w := request(h, pairingPost(body)); w.Code != 409 {
		t.Fatal("replayed request")
	}
}
